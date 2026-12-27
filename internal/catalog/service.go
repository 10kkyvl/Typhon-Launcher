package catalog

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"typhon/internal/platform"
	"typhon/internal/settings"
	"typhon/internal/storage"
	"typhon/internal/titles"
	"typhon/internal/uierr"
)

const (
	// Ниже этого числа запросов накладные расходы на воркеров съедают выигрыш.
	parallelResolveFloor = 256

	gamesVersion     = 1
	overridesVersion = 1
	maxAliasLen      = 120
	defaultSearchCap = 20
)

var (
	errNotFound          = uierr.New("catalog.game_not_found", "игра не найдена")
	errEmptyIGDBID       = uierr.New("catalog.no_igdb_id", "не указан IGDB id")
	errEmptyCatalogTitle = uierr.New("catalog.no_title", "укажите название игры")
	errDuplicateID       = uierr.New("catalog.duplicate_id", "игра с таким идентификатором уже есть")
	errNothingToLearn    = uierr.New("catalog.nothing_to_learn", "нечего запоминать")
)

type Service struct {
	redirects             map[string]string
	remote                RemoteCatalog
	mu                    sync.RWMutex
	epoch                 uint64
	gamesPath             string
	overridesPath         string
	recommendationPath    string
	recommendationLoadErr error
	games                 []Game
	startupProvisions     map[string]bool
	overrides             []MatchOverride
	overrideMap           map[string]string
	idx                   *index
	compat                func(igdbID string) (works, total int, ok bool)
	recommendationLibrary RecommendationLibrarySource
	preferences           RecommendationPreferences
	browseSnapshots       map[string]browseSnapshot
	discoveryPages        map[string]GamePage
	discoveryGames        map[string]discoveryGame
	recommendationCatalog *recommendationCatalog
	preferencesGen        uint64
	clock                 func() time.Time
	pruneMu               sync.Mutex
	lastPrune             time.Time
	life                  pageLife
	emit                  func(name string, data any)
	related               relatedCache
}

func NewService() (*Service, error) {
	dir, err := settings.ConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve config dir: %w", err)
	}
	return NewServiceAt(dir)
}

//wails:ignore
func NewServiceAt(dir string) (*Service, error) {
	if dir == "" {
		return nil, errors.New("catalog dir unavailable")
	}
	s := &Service{overrideMap: map[string]string{}, clock: time.Now, emit: platform.Emit}
	s.gamesPath = filepath.Join(dir, "catalog.json")
	s.overridesPath = filepath.Join(dir, "match_overrides.json")
	s.recommendationPath = filepath.Join(dir, "recommendation.json")
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Service) load() error {
	if err := loadList(s.gamesPath, gamesVersion, &s.games); err != nil {
		return fmt.Errorf("load catalog: %w", err)
	}
	if err := loadList(s.overridesPath, overridesVersion, &s.overrides); err != nil {
		return fmt.Errorf("load match overrides: %w", err)
	}
	if err := loadList(filepath.Join(filepath.Dir(s.gamesPath), "catalog-redirects.json"), 1, &s.redirects); err != nil {
		return err
	}
	if err := s.loadRecommendations(); err != nil {
		s.recommendationLoadErr = err
		s.preferences = defaultRecommendationPreferences()
		s.preferencesGen++
		slog.Warn("recommendation preferences unavailable; using general catalog", "error", err)
	}
	known := map[string]bool{}
	for _, g := range s.games {
		known[g.ID] = true
	}
	for old := range s.redirects {
		target := s.resolveIDLocked(old)
		if !known[old] || target == "" || !known[target] {
			return fmt.Errorf("invalid catalog redirect %q", old)
		}
	}
	games, changed := sanitize(s.games)
	s.games = games
	s.rebuildLocked()
	if changed {
		if err := s.persistGamesLocked(); err != nil {
			return fmt.Errorf("save catalog: %w", err)
		}
		slog.Info("catalog sanitized", "games", len(s.games))
	}
	return nil
}

func loadList(path string, version int, out any) error {
	err := storage.Load(path, version, nil, out)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// rebuildLocked двигает эпоху: любое изменение каталога или переопределений
// может изменить исход матчинга, и по эпохе потребители понимают, что прошлый
// результат больше не действителен.
func (s *Service) rebuildLocked() {
	for i := range s.games {
		s.games[i].Genres = canonicalGenres(s.games[i].Genres)
	}
	s.epoch++
	s.idx = buildIndex(s.games)
	for old := range s.redirects {
		target := s.resolveIDLocked(old)
		if pos, ok := s.idx.byID[target]; ok {
			if oldPos, exists := s.idx.byID[old]; exists && oldPos != pos {
				s.idx.entries[oldPos].matchable = false
				addPosting(s.idx.redirectGroup, target, oldPos)
				s.idx.redirectTarget[oldPos] = pos
			}
			s.idx.byID[old] = pos
		}
	}

	s.overrideMap = make(map[string]string, len(s.overrides))
	for _, o := range s.overrides {
		if o.Pattern == "" || o.GameID == "" {
			continue
		}
		s.overrideMap[o.Pattern] = o.GameID
	}
}

func (s *Service) persistGamesLocked() error {
	if s.gamesPath == "" {
		return errors.New("catalog path unavailable")
	}
	if err := storage.SaveList(s.gamesPath, gamesVersion, s.games); err != nil {
		return uierr.Wrap("catalog.save_failed", err)
	}
	return nil
}

func (s *Service) persistOverridesLocked() error {
	if s.overridesPath == "" {
		return errors.New("match overrides path unavailable")
	}
	if err := storage.Save(s.overridesPath, overridesVersion, s.overrides); err != nil {
		return uierr.Wrap("catalog.save_failed", err)
	}
	return nil
}

// addToIndexLocked добавляет игру в индекс, не пересобирая его целиком, и
// двигает эпоху: новая запись меняет исход матчинга ровно так же, как её
// правка через rebuildLocked.
//
// Индекс не хранит вторую копию Game на запись — idx.games ссылается на тот
// же бэкинг-массив, что и s.games. Append в s.games (вызывающей стороной, до
// этого вызова) мог его перевыделить, поэтому ссылку внутри индекса нужно
// обновлять здесь же: иначе idx.games останется смотреть на СТАРЫЙ массив, а
// позиции, которые idx.add только что завёл, окажутся вне его длины.
func (s *Service) addToIndexLocked(game Game) {
	s.idx.games = s.games
	s.idx.add(game)
	s.epoch++
}

// updateIndexAtLocked refreshes the index entry at pos after s.games[pos] was
// overwritten in place (a durable catalog page merge or a link-reconciliation
// pass touching an existing record). Unlike rebuildLocked it does not walk or
// re-canonicalize the whole catalog — only the postings for pos change — but
// it still moves the epoch: the record's new content can change matching
// outcomes exactly like an edit through rebuildLocked would.
func (s *Service) updateIndexAtLocked(pos int, old Game) {
	s.idx.games = s.games
	s.idx.update(pos, old)
	s.epoch++
}

// Epoch — версия того, от чего зависит матчинг: содержимого каталога и
// активного словаря названий. Числа сворачиваются в одно через FNV-1a, чтобы
// в релизе хранилось одно поле, а не два: сравнивается оно только на
// равенство, порядок и разница значений смысла не имеют.
//
//wails:ignore
func (s *Service) Epoch() uint64 {
	s.mu.RLock()
	catalogEpoch := s.epoch
	s.mu.RUnlock()

	const (
		offset = 14695981039346656037
		prime  = 1099511628211
	)
	h := uint64(offset)
	for _, part := range [2]uint64{catalogEpoch, titles.Generation()} {
		for i := 0; i < 8; i++ {
			h ^= (part >> (8 * i)) & 0xff
			h *= prime
		}
	}
	if h == 0 {
		// Ноль в релизе означает «не матчилось», поэтому эпоха его не занимает.
		return 1
	}
	return h
}

func (s *Service) ListGames() []Game {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]Game(nil), s.games...)
}

// GetGame is a lookup, including the preview cache. Opening a card or
// using its identity for a durable change goes through Promote.
func (s *Service) GetGame(id string) (Game, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	game, ok := s.readGameLocked(id)
	if !ok {
		return Game{}, errNotFound
	}
	return s.withAliasesLocked(game), nil
}

// A provider identity may have been learned since the preview arrived.
func (s *Service) readGameLocked(id string) (Game, bool) {
	if game, ok := s.idx.game(id); ok {
		return game, true
	}
	preview, ok := s.discoveryGames[id]
	if !ok {
		return Game{}, false
	}
	if pos := s.idx.matchRemote(preview.game); pos >= 0 {
		return s.games[pos], true
	}
	return preview.game, true
}

// Promote returns the durable card. Only a new preview needs an
// exclusive lock. Recheck after acquiring it in case another caller
// already opened the card or learned a matching identity.
func (s *Service) Promote(id string) (Game, error) {
	s.mu.RLock()
	if game, ok := s.idx.game(id); ok {
		game = s.withAliasesLocked(game)
		s.mu.RUnlock()
		return game, nil
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.promoteDiscoveryGameLocked(id)
	if err != nil {
		return Game{}, err
	}
	game, ok := s.idx.game(id)
	if !ok {
		return Game{}, errNotFound
	}
	return s.withAliasesLocked(game), nil
}

func (s *Service) withAliasesLocked(game Game) Game {
	if _, saved := s.idx.byID[game.ID]; !saved {
		return game
	}
	game.AliasIDs = nil
	for _, pos := range s.sameGameCandidatesLocked(game) {
		other := s.games[pos]
		if other.ID != game.ID && s.sameGameLocked(other.ID, game.ID) {
			game.AliasIDs = append(game.AliasIDs, other.ID)
		}
	}
	return game
}

// sameGameCandidatesLocked returns, in catalog order, the positions that can
// be the same game as game: its redirect group, and the records sharing a
// provider id with it, together with the redirect groups of those records
// (sameGameLocked compares canonical records, so a redirected id inherits the
// identity of its target). It is a superset of what sameGameLocked accepts.
func (s *Service) sameGameCandidatesLocked(game Game) []int {
	found := map[int]struct{}{}
	canonicals := map[string]bool{}
	addCanonical := func(id string) {
		if id == "" || canonicals[id] {
			return
		}
		canonicals[id] = true
		if pos, ok := s.idx.byID[id]; ok {
			found[pos] = struct{}{}
		}
		for _, pos := range s.idx.redirectGroup[id] {
			found[pos] = struct{}{}
		}
	}
	collect := func(g Game) {
		forEachIdentityKey(g, func(key string) {
			for _, pos := range s.idx.byIdentity[key] {
				found[pos] = struct{}{}
				addCanonical(s.resolveIDLocked(s.idx.games[pos].ID))
			}
		})
	}
	children := func(g Game) {
		for _, key := range []string{g.ID, g.ServerID} {
			for _, pos := range s.idx.byParent[key] {
				found[pos] = struct{}{}
				addCanonical(s.resolveIDLocked(s.idx.games[pos].ID))
			}
		}
	}
	family := func(g Game) {
		children(g)
		if pos, ok := s.parentPosLocked(g); ok {
			found[pos] = struct{}{}
			addCanonical(s.resolveIDLocked(s.idx.games[pos].ID))
			children(s.idx.games[pos])
		}
	}
	canonical := s.resolveIDLocked(game.ID)
	addCanonical(canonical)
	collect(game)
	family(game)
	if canonicalGame, ok := s.idx.game(canonical); ok {
		collect(canonicalGame)
		family(canonicalGame)
	}
	positions := make([]int, 0, len(found))
	for pos := range found {
		positions = append(positions, pos)
	}
	slices.Sort(positions)
	return positions
}

func (s *Service) SearchGames(query string, limit int) []Game {
	if limit <= 0 {
		limit = defaultSearchCap
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.idx.search(query, limit)
}

func (s *Service) ListOverrides() []MatchOverride {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]MatchOverride(nil), s.overrides...)
}

//wails:ignore
func (s *Service) Resolve(q Query) Match {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return conservativeMatch(s.idx.resolve(normalizeQuery(q), s.overrideMap), s.remote != nil)
}

// ResolveAll — самая тяжёлая операция каталога: пачка на 20 тысяч названий
// против каталога на 50 тысяч игр считается около двух с половиной секунд в
// один поток. Резолв идёт воркерами по числу ядер, результат кладётся в
// заранее выделенный слайс по индексу запроса — порядок не зависит от
// планировщика.
//
// Читательский лок держится всё это время, а не снимается после снимка
// указателя: индекс дописывается на месте (AddGame, Provision), поэтому
// снимок не защищает от одновременной записи — это ловил
// TestResolveAllRacesWithCatalogWrites. Записи в каталог редки и коротки, а
// чтения из UI друг друга больше не блокируют.
//
//wails:ignore
func (s *Service) ResolveAll(queries []Query) []Match {
	out := make([]Match, len(queries))
	if len(queries) == 0 {
		return out
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	idx, overrides := s.idx, s.overrideMap

	workers := runtime.NumCPU()
	if workers > len(queries) {
		workers = len(queries)
	}
	if workers <= 1 || len(queries) < parallelResolveFloor {
		for i, q := range queries {
			out[i] = conservativeMatch(idx.resolve(normalizeQuery(q), overrides), s.remote != nil)
		}
		return out
	}

	// Воркеров ровно workers, и каждый забирает свой непрерывный кусок — это
	// и есть ограничение параллелизма. errgroup здесь не нужен: resolve только
	// читает индекс и не может дать ошибку, а его Wait возвращал бы значение,
	// которое некуда девать.
	var wg sync.WaitGroup
	chunk := (len(queries) + workers - 1) / workers
	for start := 0; start < len(queries); start += chunk {
		end := start + chunk
		if end > len(queries) {
			end = len(queries)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := start; i < end; i++ {
				out[i] = conservativeMatch(idx.resolve(normalizeQuery(queries[i]), overrides), s.remote != nil)
			}
		}()
	}
	wg.Wait()
	return out
}

//wails:ignore
func (s *Service) Provision(queries []Query) (map[string]Game, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	created := 0
	out := make(map[string]Game, len(queries))
	for _, q := range queries {
		q = normalizeQuery(q)
		if q.Normalized == "" {
			continue
		}
		if _, ok := out[q.Normalized]; ok {
			continue
		}
		if positions := s.idx.byTitle[q.Normalized]; len(positions) > 0 {
			game := s.idx.games[positions[0]]
			canonical := s.resolveIDLocked(game.ID)
			if canonicalGame, ok := s.idx.game(canonical); ok {
				game = canonicalGame
			}
			out[q.Normalized] = game
			continue
		}
		game := newGame(q)
		s.games = append(s.games, game)
		s.addToIndexLocked(game)
		out[q.Normalized] = game
		created++
	}
	if created > 0 {
		if err := s.persistGamesLocked(); err != nil {
			s.games = s.games[:len(s.games)-created]
			s.rebuildLocked()
			return nil, fmt.Errorf("save catalog: %w", err)
		}
		slog.Info("catalog games provisioned", "created", created, "total", len(s.games))
	}
	if s.startupProvisions != nil {
		for _, g := range out {
			s.startupProvisions[g.ID] = true
		}
	}
	return out, nil
}

func (s *Service) AddGame(game Game) (Game, error) {
	game.Title = strings.TrimSpace(game.Title)
	if game.Title == "" {
		return Game{}, errEmptyCatalogTitle
	}
	if game.ID == "" {
		game.ID = NewID()
	}
	if game.SortTitle == "" {
		game.SortTitle = sortTitle(game.Title)
	}
	if game.CreatedAt.IsZero() {
		game.CreatedAt = time.Now()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.idx.byID[game.ID]; exists {
		return Game{}, errDuplicateID
	}
	s.games = append(s.games, game)
	s.addToIndexLocked(game)
	if err := s.persistGamesLocked(); err != nil {
		// Память и индекс не должны уходить вперёд файла: иначе карточка
		// есть до перезапуска, а повтор добавления упирается в дубль.
		s.games = s.games[:len(s.games)-1]
		s.rebuildLocked()
		return Game{}, fmt.Errorf("save catalog: %w", err)
	}
	return game, nil
}

//wails:ignore
func (s *Service) EnsureGame(title string, year int) (Game, error) {
	games, err := s.Provision([]Query{{Title: title, Year: year}})
	if err != nil {
		return Game{}, err
	}
	normalized := titles.Normalize(title)
	game, ok := games[normalized]
	if !ok {
		return Game{}, errNotFound
	}
	return game, nil
}

// MatchUndo is what LearnMatch changed, kept so that a caller whose own
// follow-up write fails can take the rule back without touching a rule that
// was already there. The zero value undoes nothing.
type MatchUndo struct {
	pattern  string
	learned  MatchOverride
	previous *MatchOverride
	aliasOf  string
}

//wails:ignore
func (s *Service) LearnMatch(normalized, gameID string) (MatchUndo, error) {
	normalized = strings.TrimSpace(normalized)
	if normalized == "" || gameID == "" {
		return MatchUndo{}, errNothingToLearn
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	pos, ok := s.idx.byID[gameID]
	if !ok {
		return MatchUndo{}, errNotFound
	}
	game := s.idx.games[pos]

	previousOverrides := append([]MatchOverride(nil), s.overrides...)
	undo := MatchUndo{pattern: normalized}

	learned := MatchOverride{Pattern: normalized, GameID: gameID, CreatedAt: time.Now()}
	replaced := false
	for i := range s.overrides {
		if s.overrides[i].Pattern == normalized {
			prev := s.overrides[i]
			undo.previous = &prev
			s.overrides[i] = learned
			replaced = true
			break
		}
	}
	if !replaced {
		s.overrides = append(s.overrides, learned)
	}
	undo.learned = learned
	if err := s.persistOverridesLocked(); err != nil {
		s.overrides = previousOverrides
		return MatchUndo{}, fmt.Errorf("save overrides: %w", err)
	}

	if learnable(normalized, game) {
		for i := range s.games {
			if s.games[i].ID != gameID {
				continue
			}
			previousAliases := s.games[i].Aliases
			s.games[i].Aliases = append(s.games[i].Aliases, normalized)
			if err := s.persistGamesLocked(); err != nil {
				s.games[i].Aliases = previousAliases
				s.overrides = previousOverrides
				revertErr := s.persistOverridesLocked()
				s.rebuildLocked()
				return MatchUndo{}, errors.Join(fmt.Errorf("save catalog: %w", err), revertErr)
			}
			undo.aliasOf = gameID
			break
		}
	}
	s.rebuildLocked()
	slog.Info("match override saved", "pattern", normalized, "game", gameID)
	return undo, nil
}

// UndoMatch puts back what the LearnMatch that returned undo changed: the
// rule it replaced, or no rule if there was none, and the alias it added. A
// rule written for the same pattern since then is not undone, because it is
// somebody else's answer. ForgetMatch cannot do this job: it would also erase
// the rule that was there before.
//
//wails:ignore
func (s *Service) UndoMatch(undo MatchUndo) error {
	if undo.pattern == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if undo.aliasOf != "" {
		for i := range s.games {
			if s.games[i].ID != undo.aliasOf {
				continue
			}
			at := slices.Index(s.games[i].Aliases, undo.pattern)
			if at < 0 {
				break
			}
			before := s.games[i].Aliases
			s.games[i].Aliases = slices.Delete(slices.Clone(before), at, at+1)
			if err := s.persistGamesLocked(); err != nil {
				s.games[i].Aliases = before
				return fmt.Errorf("save catalog: %w", err)
			}
			break
		}
	}

	for i := range s.overrides {
		current := s.overrides[i]
		if current.Pattern != undo.pattern {
			continue
		}
		if current.GameID != undo.learned.GameID || !current.CreatedAt.Equal(undo.learned.CreatedAt) {
			break
		}
		previousOverrides := append([]MatchOverride(nil), s.overrides...)
		if undo.previous != nil {
			s.overrides[i] = *undo.previous
		} else {
			s.overrides = slices.Delete(slices.Clone(s.overrides), i, i+1)
		}
		if err := s.persistOverridesLocked(); err != nil {
			s.overrides = previousOverrides
			s.rebuildLocked()
			return fmt.Errorf("save overrides: %w", err)
		}
		break
	}
	s.rebuildLocked()
	return nil
}

//wails:ignore
func (s *Service) ForgetMatch(normalized string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.overrides {
		if s.overrides[i].Pattern != normalized {
			continue
		}
		s.overrides = append(s.overrides[:i], s.overrides[i+1:]...)
		if err := s.persistOverridesLocked(); err != nil {
			return err
		}
		s.rebuildLocked()
		return nil
	}
	return nil
}

func learnable(normalized string, game Game) bool {
	if len(normalized) > maxAliasLen || len(normalized) < 2 {
		return false
	}
	if normalized == titles.Normalize(game.Title) {
		return false
	}
	for _, alias := range game.Aliases {
		if titles.Normalize(alias) == normalized {
			return false
		}
	}
	return true
}

func normalizeQuery(q Query) Query {
	q.Title = strings.TrimSpace(q.Title)
	if q.Normalized == "" {
		q.Normalized = titles.Normalize(q.Title)
	} else {
		q.Normalized = titles.Normalize(q.Normalized)
	}
	return q
}

func newGame(q Query) Game {
	title := q.Title
	if title == "" {
		title = q.Normalized
	}
	game := Game{
		ID:          NewID(),
		Title:       title,
		SortTitle:   sortTitle(title),
		Developer:   q.Developer,
		ExternalIDs: q.ExternalIDs,
		Provisional: true,
		CreatedAt:   time.Now(),
	}
	if q.Year > 0 {
		year := q.Year
		game.ReleaseYear = &year
	}
	return game
}

func sortTitle(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	for _, article := range []string{"the ", "a ", "an "} {
		if strings.HasPrefix(lower, article) {
			return strings.TrimSpace(lower[len(article):])
		}
	}
	return lower
}

//wails:ignore
func NewID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("c%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

//wails:ignore
func (s *Service) TitleOf(id string) string {
	if id == "" {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	game, ok := s.idx.game(id)
	if !ok {
		return ""
	}
	return game.Title
}

// TitlesOf returns a title at each requested position, including a
// blank for a missing ID. Redirects follow the same index as TitleOf.
// A caller scanning many batches may reuse the previous result buffer.
//
//wails:ignore
func (s *Service) TitlesOf(ids, reuse []string) []string {
	out := slices.Grow(reuse[:0], len(ids))[:len(ids)]
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i, id := range ids {
		if pos, ok := s.idx.byID[id]; ok && id != "" {
			out[i] = s.idx.games[pos].Title
		} else {
			out[i] = ""
		}
	}
	return out
}

// GamesForArt preserves the requested keys. Only stored games own media.
// A cached preview may refer to a game learned since that page arrived.
//
//wails:ignore
func (s *Service) GamesForArt(ids []string) map[string]Game {
	out := make(map[string]Game)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if _, seen := out[id]; id == "" || seen {
			continue
		}
		game, ok := s.readGameLocked(id)
		if !ok {
			continue
		}
		if _, stored := s.idx.byID[game.ID]; stored {
			out[id] = game
		}
	}
	return out
}

//wails:ignore
func (s *Service) IGDBIDOf(id string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.igdbIDLocked(id)
}

func (s *Service) igdbIDLocked(id string) string {
	if id == "" {
		return ""
	}
	game, ok := s.idx.game(id)
	if !ok {
		return ""
	}
	return game.ExternalIDs.IGDB
}

//wails:ignore
func (s *Service) GameByIGDB(igdbID string) (Game, bool) {
	igdbID = strings.TrimSpace(igdbID)
	if igdbID == "" {
		return Game{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.gameByIGDBLocked(igdbID)
}

// gameByIGDBLocked assumes s.mu is already held; sync.Mutex is not reentrant,
// so it must not call GameByIGDB itself.
func (s *Service) gameByIGDBLocked(igdbID string) (Game, bool) {
	pos, ok := s.idx.byExternal["igdb:"+strings.ToLower(igdbID)]
	if !ok {
		return Game{}, false
	}
	return s.idx.games[pos], true
}

//wails:ignore
func (s *Service) EnsureByIGDB(igdbID, title string) (Game, error) {
	igdbID = strings.TrimSpace(igdbID)
	title = strings.TrimSpace(title)
	if igdbID == "" {
		return Game{}, errEmptyIGDBID
	}
	if title == "" {
		return Game{}, errEmptyCatalogTitle
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if game, ok := s.gameByIGDBLocked(igdbID); ok {
		return game, nil
	}

	game := provisionalIGDBGame(igdbID, title)
	s.games = append(s.games, game)
	s.rebuildLocked()
	if err := s.persistGamesLocked(); err != nil {
		s.games = s.games[:len(s.games)-1]
		s.rebuildLocked()
		return Game{}, fmt.Errorf("save catalog: %w", err)
	}
	return game, nil
}

func provisionalIGDBGame(igdbID, title string) Game {
	return Game{
		ID: NewID(), Title: title, SortTitle: sortTitle(title),
		ExternalIDs: ExternalIDs{IGDB: igdbID}, Provisional: true, CreatedAt: time.Now(),
	}
}

func (s *Service) OpenByIGDB(igdbID, title string) (Game, error) {
	return s.EnsureByIGDB(igdbID, title)
}

//wails:ignore
func (s *Service) LookupByTitle(title string) (Game, bool) {
	normalized := titles.Normalize(title)
	if normalized == "" {
		return Game{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if gameID, ok := s.overrideMap[normalized]; ok {
		if game, ok := s.idx.game(gameID); ok {
			return game, true
		}
	}
	positions := s.idx.byTitle[normalized]
	if len(positions) == 0 {
		positions = s.idx.byAlias[normalized]
	}
	if len(positions) == 0 {
		return Game{}, false
	}
	game := s.idx.games[positions[0]]
	canonical := s.resolveIDLocked(game.ID)
	if canonicalGame, ok := s.idx.game(canonical); ok {
		game = canonicalGame
	}
	return game, true
}

func (s *Service) resolveIDLocked(id string) string {
	seen := map[string]bool{}
	for s.redirects[id] != "" {
		if seen[id] {
			return ""
		}
		seen[id] = true
		id = s.redirects[id]
	}
	return id
}

// parentLocked returns the canonical id of the base game the server named for
// an edition, or "" when the record has no parent or the parent is not saved.
func (s *Service) parentLocked(g Game) string {
	pos, ok := s.parentPosLocked(g)
	if !ok {
		return ""
	}
	return s.resolveIDLocked(s.idx.games[pos].ID)
}

func (s *Service) parentPosLocked(g Game) (int, bool) {
	if g.ParentID == "" {
		return 0, false
	}
	if list := s.idx.byServer[g.ParentID]; len(list) > 0 {
		return list[len(list)-1], true
	}
	if pos, ok := s.idx.byID[s.resolveIDLocked(g.ParentID)]; ok {
		return pos, true
	}
	return 0, false
}

//wails:ignore
func (s *Service) SameGame(a, b string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sameGameLocked(a, b)
}
func (s *Service) sameGameLocked(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a = s.resolveIDLocked(a)
	b = s.resolveIDLocked(b)
	if a == b {
		return true
	}
	x, xok := s.idx.game(a)
	y, yok := s.idx.game(b)
	if !xok || !yok {
		return false
	}
	// An edition and its base game share files, so they are one game; so are
	// two editions of the same base game. Only one level is followed.
	px, py := s.parentLocked(x), s.parentLocked(y)
	if px == b || py == a || (px != "" && px == py) {
		return true
	}
	if x.ExternalIDs.IGDB != "" && y.ExternalIDs.IGDB != "" {
		if x.ExternalIDs.IGDB == y.ExternalIDs.IGDB {
			return true
		}
		for _, id := range x.ProviderLinks["igdb"] {
			if id == y.ExternalIDs.IGDB {
				return true
			}
		}
		for _, id := range y.ProviderLinks["igdb"] {
			if id == x.ExternalIDs.IGDB {
				return true
			}
		}
		return false
	}
	linked := func(g, other Game) bool {
		if other.ExternalIDs.IGDB != "" {
			return false
		}
		for _, id := range g.ProviderLinks["steam"] {
			if id == other.ExternalIDs.Steam && id != "" {
				return true
			}
		}
		return false
	}
	return linked(x, y) || linked(y, x)
}

// EnsureSyncGames commits missing provisional identities in a single save.
// Return the alias set after indexing the whole batch.
//
//wails:ignore
func (s *Service) EnsureSyncGames(ids, names []string) ([]Game, error) {
	if len(ids) != len(names) {
		return nil, errors.New("catalog: missing sync titles")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	games := make([]Game, len(ids))
	byID := make(map[string]Game, len(ids))
	var extra []Game
	for i, raw := range ids {
		id, title := strings.TrimSpace(raw), strings.TrimSpace(names[i])
		if id == "" {
			return nil, errEmptyIGDBID
		}
		if title == "" {
			return nil, errEmptyCatalogTitle
		}
		game, ok := s.gameByIGDBLocked(id)
		if !ok {
			game, ok = byID[id]
			if !ok {
				game = provisionalIGDBGame(id, title)
				byID[id] = game
				extra = append(extra, game)
			}
		}
		games[i] = game
	}
	if len(extra) > 0 {
		before := len(s.games)
		s.games = append(s.games, extra...)
		s.rebuildLocked()
		if err := s.persistGamesLocked(); err != nil {
			s.games = s.games[:before]
			s.rebuildLocked()
			return nil, fmt.Errorf("save catalog: %w", err)
		}
	}
	for i, g := range games {
		games[i] = s.withAliasesLocked(g)
		if s.startupProvisions != nil {
			s.startupProvisions[g.ID] = true
		}
	}
	return games, nil
}
