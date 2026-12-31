package titles

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Parsed struct {
	Base       string
	Normalized string
	Edition    string
	Version    string
	RawVersion string
	Languages  []string
	Year       int
	Tags       []string
	DLCCount   int
	// Platform is one of Consoles() when the name says so explicitly, empty for
	// a PC release.
	Platform string
}

func (d *Dict) Parse(raw string) Parsed {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Parsed{}
	}

	s = reExt.ReplaceAllString(s, "")
	s = reURL.ReplaceAllString(s, " ")
	s = reWWW.ReplaceAllString(s, " ")
	s, platform := extractConsole(s)

	s, markerTags := d.extractMarkers(s)
	// A bracket beginning with a version is release metadata, including
	// bundled fixes/download notes. Keep recognized fields for extraction.
	s = reBracket.ReplaceAllStringFunc(s, func(bracket string) string {
		inner := strings.TrimSpace(bracket[1 : len(bracket)-1])
		if reReleaseBracketStart.MatchString(inner) {
			_, raw, version := extractVersion("(" + inner + ")")
			// In a metadata bracket, a separated V cannot be a title's Roman
			// numeral. Retain its marker so the second extraction sees it too.
			if raw != "" && raw[0] >= '0' && raw[0] <= '9' {
				raw = "v" + version
			}
			_, langs, _ := d.extractLangAndDashTags(inner)
			return "(" + raw + " " + strings.Join(langs, " ") + " " + reDLCCount.FindString(inner) + ")"
		}
		if m := reRepackerBracket.FindStringSubmatch(inner); m != nil {
			return "[" + m[1] + " Repack]"
		}
		return bracket
	})
	s, rawVersion, version := extractVersionNotes(s, d.versionBracketNote)
	for {
		cleaned, extra, _ := extractVersionNotes(s, d.versionBracketNote)
		if extra == "" {
			break
		}
		s = cleaned
	}
	s = stripBonusSuffix(s)
	s, dlcCount := extractDLCCount(s)
	s, year, bracketLangs, bracketTags := d.extractBrackets(s)
	for {
		next, y, ls, ts := d.extractBrackets(s)
		if next == s {
			break
		}
		s = next
		if y != 0 {
			year = y
		}
		bracketLangs = append(bracketLangs, ls...)
		bracketTags = append(bracketTags, ts...)
	}
	s, dashLangs, dashTags := d.extractLangAndDashTags(s)

	s = reDecimalDot.ReplaceAllString(s, "${1}\x00${2}")
	s = reSepRun.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "\x00", ".")
	s = reSpaceRun.ReplaceAllString(s, " ")
	s = strings.Trim(s, " -,:;|\u2014\u2013")

	var words []string
	if s != "" {
		words = strings.Fields(s)
	}

	words, edition, scanTags := d.trailingScan(words)

	base := strings.Join(words, " ")
	base = strings.Trim(base, " -,:;|\u2014\u2013")

	var languages []string
	languages = append(languages, bracketLangs...)
	languages = append(languages, dashLangs...)
	if len(languages) == 0 {
		languages = nil
	}

	var tags []string
	tags = append(tags, markerTags...)
	tags = append(tags, bracketTags...)
	tags = append(tags, dashTags...)
	tags = append(tags, scanTags...)
	if hasHotfixAfterVersion(raw) {
		tags = append(tags, "hotfix")
	}
	tags = uniqueSortedLower(tags)

	return Parsed{
		Base:       base,
		Normalized: Normalize(base),
		Edition:    edition,
		Version:    version,
		RawVersion: rawVersion,
		Languages:  languages,
		Year:       year,
		Tags:       tags,
		DLCCount:   dlcCount,
		Platform:   platform,
	}
}

func hasHotfixAfterVersion(raw string) bool {
	loc := versionLocation(raw)
	if loc == nil {
		return false
	}
	if reHotfixWord.MatchString(raw[loc[0]:loc[1]]) {
		return true
	}
	return reHotfixWord.MatchString(raw[loc[1]:])
}

// extractMarkers снимает маркеры раздачи: то, что источник дописывает за «|»
// или за последним длинным тире — «Portable», «Архив», «P2P», «GOG»,
// «RePack от xatab». Сегмент выбрасывается только целиком опознанным: «| Season
// 1» в «A Rat's Quest | Season 1 — v1.0 | GOG» остаётся частью названия.
func (d *Dict) extractMarkers(s string) (string, []string) {
	var tags []string

	// A language list such as (RUS|ENG) is part of the title metadata bracket;
	// only a top-level pipe starts a source marker segment.
	parts := splitTopLevelPipes(s)
	kept := parts[:1:1]
	for _, seg := range parts[1:] {
		found, ok := d.markerSegment(seg)
		if !ok {
			kept = append(kept, seg)
			continue
		}
		tags = append(tags, found...)
	}
	s = strings.Join(kept, "|")

	for _, dash := range []string{"\u2014", "\u2013"} {
		i := strings.LastIndex(s, dash)
		if i < 0 {
			continue
		}
		found, ok := d.markerSegment(s[i+len(dash):])
		if !ok {
			continue
		}
		tags = append(tags, found...)
		s = s[:i] + " "
	}

	return s, tags
}

func splitTopLevelPipes(s string) []string {
	parts := []string{}
	start, depth := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			if depth > 0 {
				depth--
			}
		case '|':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	return append(parts, s[start:])
}

// markerSegment опознаёт один сегмент маркера. Пустой сегмент — это висящий
// разделитель, и он тоже выбрасывается.
func (d *Dict) markerSegment(seg string) ([]string, bool) {
	seg = strings.TrimSpace(seg)
	if seg == "" {
		return nil, true
	}
	if m := reMarkerRepack.FindStringSubmatch(seg); m != nil {
		kind := "repack"
		if strings.Contains(strings.ToLower(m[1]), "rip") {
			kind = "steam-rip"
		}
		tags := []string{kind}
		if slug := d.repackerSlug(m[2]); slug != "" {
			tags = append(tags, slug)
		}
		return tags, true
	}
	if tag, ok := d.markerPhrase(Normalize(seg)); ok {
		return []string{tag}, true
	}
	return nil, false
}

func extractDLCCount(s string) (string, int) {
	loc := reDLCCount.FindStringSubmatchIndex(s)
	if loc == nil {
		return s, 0
	}
	n, err := strconv.Atoi(s[loc[2]:loc[3]])
	if err != nil {
		return s, 0
	}
	newS := s[:loc[0]] + " " + s[loc[1]:]
	return newS, n
}

func stripBonusSuffix(s string) string {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			if depth > 0 {
				depth--
			}
		case '+':
			if depth != 0 || i == 0 || !unicode.IsSpace(rune(s[i-1])) {
				continue
			}
			if reBonusSuffix.MatchString(s[i:]) {
				return s[:i] + " "
			}
		}
	}
	return s
}

func extractVersion(s string) (string, string, string) {
	return extractVersionNotes(s, nil)
}

// versionLocation returns the submatch bounds of the release version, or nil.
// Everything a feed writes after it is packaging, not the game's name.
func versionLocation(s string) []int {
	patterns := []*regexp.Regexp{reBuildVer, reUpdateVer, rePatchVer, reHotfixVer, reRevVerDot, reCSVer, reVVer, reVVerCode, reVVerDirectCode, reVVerSpace, reRVer}

	bestStart := -1
	var bestLoc []int
	for _, re := range patterns {
		for _, loc := range re.FindAllStringSubmatchIndex(s, -1) {
			prefix := strings.TrimSpace(s[:loc[0]])
			// A build hash must contain a number; a word like "defaced" can
			// be a real title after the verb Build.
			if re == reBuildVer && !strings.ContainsAny(s[loc[2]:loc[3]], "0123456789") {
				continue
			}
			// Build is also a title verb: Demolish & Build 2018. A
			// conjunction is not a release marker, regardless of its number.
			if re == reBuildVer && (strings.HasSuffix(prefix, "&") || strings.HasSuffix(strings.ToLower(prefix), " and")) {
				continue
			}
			// V2/V3/V4 belong to titles such as Sniper Elite and Danganronpa.
			// Keep a bare capital V-number in title text; brackets/separators
			// still make it a release marker, and V1.2 remains a version.
			if re == reVVer && s[loc[0]] == 'V' && loc[2] == loc[0]+1 {
				last, _ := utf8.DecodeLastRuneInString(prefix)
				if _, err := strconv.Atoi(s[loc[2]:loc[3]]); err == nil && !strings.ContainsRune("([{–—-|", last) {
					continue
				}
			}
			// A title token such as «V1RUZ» starts with the same bytes as a
			// compact numeric version. Without a delimiter after the number this
			// is a title word, not a release marker.
			if re == reVVer && loc[3] < len(s) && unicode.IsLetter(mustDecodeRune(s[loc[3]:])) && !strings.ContainsAny(s[loc[2]:loc[3]], "._") {
				continue
			}
			// In a fully lowercase title, a separated v is ambiguous with a
			// Roman numeral. Keep the title token and extract only the number.
			if re == reVVerSpace && (s[loc[0]] == 'V' || s[:loc[0]] == strings.ToLower(s[:loc[0]])) {
				loc[0] = loc[2]
			}
			if bestStart == -1 || loc[0] < bestStart {
				bestStart = loc[0]
				bestLoc = loc
			}
		}
	}
	// «v.Build 123» and «(v. Build 123)» are one release marker. The build
	// regexp starts at Build, so extend only a lowercase v prefix; an uppercase
	// V before Build can still be a title's Roman numeral.
	if bestLoc != nil {
		prefix := s[:bestLoc[0]]
		if loc := reVersionPrefix.FindStringIndex(prefix); loc != nil && len(s) > bestLoc[0] && !unicode.IsDigit(mustDecodeRune(s[bestLoc[0]:])) {
			// reVersionPrefix includes the separating space/bracket in its
			// match; extend from the lowercase v itself.
			if v := strings.LastIndex(prefix[loc[0]:loc[1]], "v"); v >= 0 {
				bestLoc[0] = loc[0] + v
			}
		}
	}
	return bestLoc
}

func mustDecodeRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// extractVersionNotes removes the version and the build notes that trail it.
// note decides whether a bracket right behind the version belongs to it; a nil
// note keeps every bracket, as inside a bracket there is nothing left to trail.
func extractVersionNotes(s string, note func(string) bool) (string, string, string) {
	bestLoc := versionLocation(s)
	if bestLoc == nil {
		return s, "", ""
	}

	raw := s[bestLoc[0]:bestLoc[1]]
	ver := s[bestLoc[2]:bestLoc[3]]
	end := bestLoc[1]
	for {
		if loc := reVersionContinuation.FindStringIndex(s[end:]); loc != nil {
			end += loc[1]
			continue
		}
		if loc := reVersionWordContinuation.FindStringIndex(s[end:]); loc != nil {
			end += loc[1]
			continue
		}
		if loc := reVersionSpaceContinuation.FindStringIndex(s[end:]); loc != nil {
			// A single four-digit year after a version is usually release-date
			// context, not a spaced build number. Keep it in the title so the
			// year-aware matcher can still inspect the original source. Number
			// chains such as "185 531" remain release metadata.
			if fields := strings.Fields(s[end+loc[0] : end+loc[1]]); len(fields) == 1 && reYear.MatchString(fields[0]) {
				break
			}
			end += loc[1]
			continue
		}
		if loc := reVersionLetterContinuation.FindStringIndex(s[end:]); loc != nil {
			end += loc[1]
			continue
		}
		loc := reVersionBracket.FindStringSubmatchIndex(s[end:])
		if loc == nil || note == nil || !note(s[end+loc[2]:end+loc[3]]) {
			break
		}
		end += loc[1]
	}
	newS := s[:bestLoc[0]] + " " + s[end:]
	return newS, strings.TrimSpace(raw), ver
}

// versionBracketNote отвечает, принадлежит ли скобка сразу за версией самой
// раздаче: «v1.0 (Release)», «v2.4.0 (1181)», «v1.16.0 (Chamfron)». Год, язык и
// известные маркеры остаются тем проходам, которые опознают по ним игру.
func (d *Dict) versionBracketNote(inner string) bool {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return false
	}
	if _, ok := d.bracketMarker(inner); ok {
		return false
	}
	for _, w := range reBracketSplit.Split(inner, -1) {
		if w == "" {
			continue
		}
		lw := strings.ToLower(w)
		if reYear.MatchString(w) || reMulti.MatchString(w) || d.isLangCode(lw) {
			return false
		}
		if d.archTokens[lw] != "" {
			return false
		}
	}
	return true
}

func (d *Dict) extractBrackets(s string) (string, int, []string, []string) {
	year := 0
	var langs []string
	var tags []string

	result := reBracket.ReplaceAllStringFunc(s, func(m string) string {
		inner := strings.TrimSpace(m[1 : len(m)-1])
		if inner == "" {
			return " "
		}
		// Feed build dates are not the game's release year or a subtitle.
		if len(inner) >= 8 && len(inner) <= 10 {
			date := strings.ReplaceAll(strings.ReplaceAll(inner, "/", "-"), ".", "-")
			for _, layout := range []string{"2006-1-2", "2-1-2006"} {
				if _, err := time.Parse(layout, date); err == nil {
					return " "
				}
			}
		}
		if found, ok := d.bracketMarker(inner); ok {
			tags = append(tags, found...)
			return " "
		}
		if packageLangs, packageTags, ok := d.packageBracket(inner); ok {
			langs = append(langs, packageLangs...)
			tags = append(tags, packageTags...)
			return " "
		}
		// A service phrase can share a bracket with a known release
		// decorator, such as the language marker in
		// "+ Windows 7 Fix, MULTi6". Try the decorator-stripped form,
		// but only drop the bracket if what remains is still a dictionary
		// marker; arbitrary parenthesized title text stays intact below.
		cleanedInner, decoratorLangs, decoratorTags := d.extractLangAndDashTags(inner)
		if cleanedInner != inner {
			if found, ok := d.bracketMarker(cleanedInner); ok {
				langs = append(langs, decoratorLangs...)
				tags = append(tags, decoratorTags...)
				tags = append(tags, found...)
				return " "
			}
		}
		words := reBracketSplit.Split(inner, -1)
		var cleaned []string
		for _, w := range words {
			if w != "" {
				cleaned = append(cleaned, w)
			}
		}
		if len(cleaned) == 0 {
			return " "
		}

		knownAll := true
		skipNext := false
		var localLangs []string
		var localTags []string
		localYear := 0

		for _, w := range cleaned {
			if skipNext {
				skipNext = false
				continue
			}
			lw := strings.ToLower(w)
			switch {
			case reYear.MatchString(w):
				y, err := strconv.Atoi(w)
				if err == nil {
					localYear = y
				}
			case lw == "by":
				skipNext = true
			case d.isFiller(lw):
			case reMulti.MatchString(w) && reMulti.FindString(w) == w:
				localLangs = append(localLangs, w)
			case d.isLangCode(lw):
				localLangs = append(localLangs, strings.ToUpper(w))
			case d.archTokens[lw] != "":
				localTags = append(localTags, d.archTokens[lw])
			case d.releaseSingleTags[lw] != "":
				localTags = append(localTags, d.releaseSingleTags[lw])
			case lw == "rip" || lw == "steam":
				localTags = append(localTags, "steam-rip")
			default:
				knownAll = false
			}
		}

		if !knownAll {
			return m
		}
		if localYear != 0 {
			year = localYear
		}
		langs = append(langs, localLangs...)
		tags = append(tags, localTags...)
		return " "
	})

	return result, year, langs, tags
}

// packageBracket recognizes a parenthesized download composition such as
// "(+ 3 DLCs + Bonus OST, MULTi8)". It needs an explicit content marker, a
// release decorator, or a source marker. A bare "Online", "Multiplayer", or
// "+ Other Game" parenthetical remains part of the title.
func (d *Dict) packageBracket(inner string) ([]string, []string, bool) {
	if !rePackageBracket.MatchString(inner) {
		return nil, nil, false
	}
	lower := strings.ToLower(inner)
	contentMarker := packageContentMarker(inner)
	releaseMarker := rePackageReleaseMarker.MatchString(inner) && versionLocation(inner) != nil
	sourceMarker := reMulti.MatchString(inner) || strings.Contains(lower, "repack") || strings.Contains(lower, "steam-rip") || strings.Contains(lower, "архив") || strings.Contains(lower, "папка игры") || strings.Contains(lower, "folder")
	for _, word := range strings.FieldsFunc(inner, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("+,/|", r)
	}) {
		norm := Normalize(word)
		if _, ok := d.markerPhrase(norm); ok || norm == "steam" {
			sourceMarker = true
		}
	}
	if !contentMarker && !releaseMarker && !sourceMarker {
		return nil, nil, false
	}
	_, langs, tags := d.extractLangAndDashTags(inner)
	// Mixed source labels such as "Steam + GOG" are a package bracket rather
	// than a title subtitle. The generic bracket parser used to retain both
	// source tags; preserve that behavior while still allowing unknown bundle
	// words to disappear with the bracket.
	for _, word := range strings.FieldsFunc(inner, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("+,/|", r)
	}) {
		norm := Normalize(word)
		if tag, ok := d.markerPhrase(norm); ok {
			tags = append(tags, tag)
		}
		if norm == "steam" {
			tags = append(tags, "steam-rip")
		}
	}
	for _, marker := range []struct {
		needle string
		tag    string
	}{
		{"dlc", "dlc"},
		{"update", "update"},
		{"patch", "patch"},
		{"hotfix", "hotfix"},
		{"windows 7 fix", "windows-7-fix"},
	} {
		if strings.Contains(lower, marker.needle) {
			tags = append(tags, marker.tag)
		}
	}
	return langs, tags, true
}

var (
	// These markers describe a download composition only in their closed
	// package forms. A substring check would incorrectly remove real bracketed
	// subtitles such as "Patch Quest", "Bonus Round" and "+ Patchwork".
	rePackageDLCCount = regexp.MustCompile(`(?i)\b\d+\s+dlc(?:'s|s)?\b`)
	rePackageDLCBare  = regexp.MustCompile(`(?i)(?:^|[+,/])\s*dlc(?:'s|s)?\s*(?:[,/+]\s*|$)`)
	rePackageBonus    = regexp.MustCompile(`(?i)\bbonus\s+(?:content|dlc(?:'s|s)?|osts?|soundtracks?|wallpapers?|extras?)\b`)
	rePackageAudio    = regexp.MustCompile(`(?i)(?:^|[+])\s*(?:osts?|soundtracks?)\s*(?:[,/+]\s*|$)`)
	rePackagePatchVer = regexp.MustCompile(`(?i)\b(?:patch|update|hotfix)\s*[#._-]?\s*\d+(?:[./]\d+)*\b`)
	rePackageVersion  = regexp.MustCompile(`(?i)\bversion\s+\d+(?:[._-]\d+)*\b`)
	rePackageBuild    = regexp.MustCompile(`(?i)\bbuild(?:id)?[.#_ -]*\d+\b`)
	rePackageFixed    = regexp.MustCompile(`(?i)\b(?:windows\s+7\s+fix|denuvoless|compressed)\b`)
)

func packageContentMarker(inner string) bool {
	return rePackageDLCCount.MatchString(inner) ||
		rePackageDLCBare.MatchString(inner) ||
		rePackageBonus.MatchString(inner) ||
		rePackageAudio.MatchString(inner) ||
		rePackagePatchVer.MatchString(inner) ||
		rePackageVersion.MatchString(inner) ||
		rePackageBuild.MatchString(inner) ||
		rePackageFixed.MatchString(inner)
}

func (d *Dict) extractLangAndDashTags(s string) (string, []string, []string) {
	var langs []string
	var tags []string

	s = d.reLangCombo.ReplaceAllStringFunc(s, func(m string) string {
		parts := splitLangCombo(m)
		for _, p := range parts {
			langs = append(langs, strings.ToUpper(p))
		}
		return " "
	})
	s = reMulti.ReplaceAllStringFunc(s, func(m string) string {
		langs = append(langs, m)
		return " "
	})
	cut, singles := d.cutLangSingle(s)
	s = cut
	langs = append(langs, singles...)
	s = rePortable.ReplaceAllStringFunc(s, func(m string) string {
		tags = append(tags, "portable")
		return " "
	})
	s = reSteamRip.ReplaceAllStringFunc(s, func(m string) string {
		tags = append(tags, "steam-rip")
		return " "
	})
	if m := reByRepacker.FindStringSubmatchIndex(s); m != nil {
		if slug := d.repackerSlug(s[m[2]:m[3]]); slug != "" {
			tags = append(tags, slug)
			s = s[:m[0]] + " "
		}
	}
	s = reRepackBy.ReplaceAllStringFunc(s, func(m string) string {
		tags = append(tags, "repack")
		if parts := reMarkerRepack.FindStringSubmatch(m); parts != nil {
			if slug := d.repackerSlug(parts[2]); slug != "" {
				tags = append(tags, slug)
			}
		}
		return " "
	})
	// A few feeds put the known repacker after a standalone attribution
	// ("[RePack] от xatab"), which is not covered when the bracket and the
	// attribution are separated. Strip only a name present in the closed
	// repacker dictionary; an unknown "by" can still be title text.
	if m := reTrailingAttribution.FindStringSubmatchIndex(s); m != nil && m[2] >= 0 {
		if slug := d.repackerSlug(s[m[2]:m[3]]); slug != "" {
			tags = append(tags, slug)
			s = s[:m[0]] + " "
		}
	}

	return s, langs, tags
}

// cutLangSingle снимает одиночный код языка. Код пишется теми же буквами, что и
// слова названия: ARA — это и арабский, и первое слово «Ara: History Untold».
// Поэтому одиночный код считается маркером раздачи только за разделителем или
// в верхнем регистре рядом со словом в обычном, и никогда — в начале строки.
func (d *Dict) cutLangSingle(s string) (string, []string) {
	var langs []string
	var out strings.Builder
	last := 0
	for _, loc := range d.reLangSingle.FindAllStringIndex(s, -1) {
		if loc[0] == 0 || !langMarkerContext(s[:loc[0]], s[loc[0]:loc[1]]) {
			continue
		}
		out.WriteString(s[last:loc[0]])
		out.WriteString(" ")
		langs = append(langs, strings.ToUpper(s[loc[0]:loc[1]]))
		last = loc[1]
	}
	if len(langs) == 0 {
		return s, nil
	}
	out.WriteString(s[last:])
	return out.String(), langs
}

func langMarkerContext(prefix, token string) bool {
	trimmed := strings.TrimRight(prefix, " \t")
	if trimmed == "" {
		return false
	}
	if strings.ContainsRune("|/,-+([", rune(trimmed[len(trimmed)-1])) ||
		strings.HasSuffix(trimmed, "\u2014") || strings.HasSuffix(trimmed, "\u2013") {
		return true
	}
	if token != strings.ToUpper(token) {
		return false
	}
	fields := strings.Fields(trimmed)
	previous := fields[len(fields)-1]
	return previous != strings.ToUpper(previous)
}

func splitLangCombo(m string) []string {
	var out []string
	cur := strings.Builder{}
	for _, r := range m {
		if r == '/' || r == '-' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func (d *Dict) trailingScan(words []string) ([]string, string, []string) {
	var edition string
	var tags []string

	for {
		matched := false
		maxLen := 5
		if len(words) < maxLen {
			maxLen = len(words)
		}
		for L := maxLen; L >= 1; L-- {
			tail := words[len(words)-L:]
			normTail := make([]string, L)
			for i, w := range tail {
				normTail[i] = normKey(w)
			}

			kind, ok := d.matchPhrase(normTail)
			if !ok && L == 1 {
				kind, ok = d.matchSingle(normTail[0])
			}
			if !ok {
				continue
			}

			remaining := words[:len(words)-L]
			if len(remaining) == 0 {
				continue
			}

			if kind == "edition" && len(remaining) > 1 && strings.EqualFold(remaining[len(remaining)-1], "the") {
				tail = words[len(words)-L-1:]
				remaining = remaining[:len(remaining)-1]
			}
			words = remaining
			if kind == "edition" {
				if edition == "" {
					edition = strings.Join(tail, " ")
				}
			} else if strings.HasPrefix(kind, "tag:") {
				tags = append(tags, strings.TrimPrefix(kind, "tag:"))
			}
			matched = true
			break
		}
		if !matched {
			break
		}
	}

	return words, edition, tags
}

func (d *Dict) matchPhrase(normTail []string) (string, bool) {
	for _, p := range d.phraseTable {
		if len(p.norm) != len(normTail) {
			continue
		}
		if equalSlices(p.norm, normTail) {
			return p.kind, true
		}
	}
	return "", false
}

func (d *Dict) matchSingle(w string) (string, bool) {
	if v, ok := d.archTokens[w]; ok {
		return "tag:" + v, true
	}
	if v, ok := d.releaseSingleTags[w]; ok {
		return "tag:" + v, true
	}
	return "", false
}

func equalSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func uniqueSortedLower(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(in))
	for _, t := range in {
		set[strings.ToLower(t)] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var diacriticMap = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ç': 'c', 'ñ': 'n', 'ý': 'y', 'ÿ': 'y',
}

// Normalize folds case, diacritics and separators in one pass. Delay the
// separator until the next word so punctuation never leaves a trailing space.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	gap := false
	for _, r := range s {
		if r >= utf8.RuneSelf {
			r = unicode.ToLower(r)
			if mapped, ok := diacriticMap[r]; ok {
				r = mapped
			}
		} else if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		switch {
		case r == '\'' || r == '’' || r == '`':
			continue
		case r == '&':
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString("and")
			gap = true
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			if gap && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			gap = false
		default:
			gap = true
		}
	}
	return b.String()
}
