package wine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// scriptRuntime подменяет CLI CrossOver shell-скриптами: так тесты проходят
// на CI, где CrossOver нет, и заодно проверяют ровно те аргументы, которые
// мы собираемся отдать настоящему бинарю.
func scriptRuntime(t *testing.T, bottles string) (Runtime, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")

	// cxbottle создаёт каталог бутыля так же, как настоящий: dosdevices с
	// диском c: и drive_c с профилем пользователя.
	cxbottle := filepath.Join(dir, "cxbottle")
	body := `#!/bin/sh
echo "cxbottle $@" >> ` + log + `
name=""
while [ $# -gt 0 ]; do
  case "$1" in
    --bottle) name="$2"; shift 2;;
    *) shift;;
  esac
done
b="` + bottles + `/$name"
mkdir -p "$b/dosdevices" "$b/drive_c/users/crossover/AppData/Roaming"
ln -sfn ../drive_c "$b/dosdevices/c:"
exit 0
`
	if err := os.WriteFile(cxbottle, []byte(body), 0o755); err != nil {
		t.Fatalf("WriteFile cxbottle: %v", err)
	}
	for _, name := range []string{"cxstart", "wineserver"} {
		path := filepath.Join(dir, name)
		script := "#!/bin/sh\necho \"" + name + " $@\" >> " + log + "\nexit 0\n"
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatalf("WriteFile %s: %v", name, err)
		}
	}
	rt := Runtime{
		Root:       dir,
		CxBottle:   cxbottle,
		CxStart:    filepath.Join(dir, "cxstart"),
		WineServer: filepath.Join(dir, "wineserver"),
		Version:    "26.3",
	}
	return rt, log
}

func newTestManager(t *testing.T) (*Manager, string, string) {
	t.Helper()
	bottles := t.TempDir()
	rt, log := scriptRuntime(t, bottles)
	m := NewManager(rt)
	m.BottlesDir = bottles
	return m, bottles, log
}

func TestEnsureCreatesBottleOnce(t *testing.T) {
	m, bottles, log := newTestManager(t)
	games := t.TempDir()
	dest := filepath.Join(games, "Demo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	first, err := m.EnsureContext(t.Context(), dest, games)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if first.Key != dest || first.Games != games || first.Drive == "" {
		t.Fatalf("bottle = %+v", first)
	}
	if _, err := os.Stat(filepath.Join(bottles, first.Name, markerName)); err != nil {
		t.Fatalf("marker: %v", err)
	}
	target, err := os.Readlink(filepath.Join(first.Path, "dosdevices", first.Drive+":"))
	if err != nil {
		t.Fatalf("Readlink: %v", err)
	}
	if target != games {
		t.Fatalf("drive target = %q, want %q", target, games)
	}

	second, err := m.EnsureContext(t.Context(), dest, games)
	if err != nil {
		t.Fatalf("Ensure again: %v", err)
	}
	if second.Name != first.Name {
		t.Fatalf("second bottle = %q, want %q", second.Name, first.Name)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("ReadFile log: %v", err)
	}
	if got := countLines(string(data), "cxbottle"); got != 1 {
		t.Fatalf("cxbottle calls = %d, want 1", got)
	}
}

func TestEnsurePassesTemplate(t *testing.T) {
	m, _, log := newTestManager(t)
	games := t.TempDir()
	dest := filepath.Join(games, "Demo")

	if _, err := m.EnsureContext(t.Context(), dest, games); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatalf("ReadFile log: %v", err)
	}
	line := string(data)
	for _, want := range []string{"--create", "--template win10_64", "--bottle Typhon-Demo-"} {
		if !contains(line, want) {
			t.Fatalf("cxbottle call %q does not contain %q", line, want)
		}
	}
}

func TestEnsureNeedsGamesPath(t *testing.T) {
	m, _, _ := newTestManager(t)
	if _, err := m.EnsureContext(t.Context(), filepath.Join(t.TempDir(), "Demo"), "  "); err == nil {
		t.Fatal("Ensure without a games path: want error")
	}
}

func TestListAndLookup(t *testing.T) {
	m, bottles, _ := newTestManager(t)
	games := t.TempDir()
	dest := filepath.Join(games, "Demo")

	created, err := m.EnsureContext(t.Context(), dest, games)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	// Чужой бутыль без метки в перечисление попадать не должен.
	if err := os.MkdirAll(filepath.Join(bottles, "Steam", "drive_c"), 0o755); err != nil {
		t.Fatalf("MkdirAll Steam: %v", err)
	}

	list, err := m.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].Name != created.Name {
		t.Fatalf("List = %+v, want only %q", list, created.Name)
	}

	found, ok := m.Lookup(filepath.Join(dest, "bin", "game.exe"))
	if !ok {
		t.Fatal("Lookup by a path inside the install dir: not found")
	}
	if found.Name != created.Name {
		t.Fatalf("Lookup = %q, want %q", found.Name, created.Name)
	}
	if _, ok := m.Lookup(filepath.Join(games, "Other", "game.exe")); ok {
		t.Fatal("Lookup for another game: want not found")
	}
}

func TestListWithoutBottlesDir(t *testing.T) {
	m, bottles, _ := newTestManager(t)
	if err := os.RemoveAll(bottles); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	got, err := m.List()
	if err != nil {
		t.Fatalf("List without the bottles dir: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, want none", got)
	}
}

func TestRemoveDeletesBottle(t *testing.T) {
	m, _, _ := newTestManager(t)
	games := t.TempDir()
	dest := filepath.Join(games, "Demo")

	created, err := m.EnsureContext(t.Context(), dest, games)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if err := m.Remove(dest); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if _, err := os.Stat(created.Path); !os.IsNotExist(err) {
		t.Fatalf("bottle still exists: %v", err)
	}
	if _, ok := m.Lookup(dest); ok {
		t.Fatal("Lookup after Remove: want not found")
	}
}

func TestRemoveUnknownIsNoError(t *testing.T) {
	m, _, _ := newTestManager(t)
	if err := m.Remove(filepath.Join(t.TempDir(), "Nope")); err != nil {
		t.Fatalf("Remove unknown: %v", err)
	}
}

// cxbottleTakingEveryDrive пишет фейковый cxbottle, который заводит бутыль
// как обычно, но занимает под фиктивные тома все буквы из driveOrder: как на
// почти полном диске, только детерминированно, а не через настоящий ENOSPC.
func cxbottleTakingEveryDrive(t *testing.T, cxbottle, bottles string) {
	t.Helper()
	body := `#!/bin/sh
name=""
while [ $# -gt 0 ]; do
  case "$1" in
    --bottle) name="$2"; shift 2;;
    *) shift;;
  esac
done
b="` + bottles + `/$name"
mkdir -p "$b/dosdevices" "$b/drive_c/users/crossover/AppData/Roaming"
ln -sfn ../drive_c "$b/dosdevices/c:"
for l in t u v w x l m n o p q r s; do
  ln -sfn /Volumes/Taken "$b/dosdevices/$l:"
done
exit 0
`
	if err := os.WriteFile(cxbottle, []byte(body), 0o755); err != nil {
		t.Fatalf("WriteFile cxbottle: %v", err)
	}
}

// TestEnsureRemovesOrphanOnDriveFailure закрывает ВАЖНО-находку: cxbottle
// --create успевает материализовать каталог бутыля (~300 МБ), а freeDrive
// после него падал без какой-либо уборки. Без метки typhon-bottle.json (её
// пишет writeMarker, который в этой ветке ещё не выполнялся) List и Lookup
// такой каталог никогда не увидят — он остаётся сиротой до ручной уборки в
// Finder. На почти полном диске пользователь получает по такому сироте на
// каждую повторную попытку установки.
func TestEnsureRemovesOrphanOnDriveFailure(t *testing.T) {
	m, bottles, _ := newTestManager(t)
	games := t.TempDir()
	dest := filepath.Join(games, "Demo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	cxbottleTakingEveryDrive(t, m.rt.CxBottle, bottles)

	if _, err := m.EnsureContext(t.Context(), dest, games); !errors.Is(err, ErrNoFreeDrive) {
		t.Fatalf("Ensure with every drive letter taken: err = %v, want ErrNoFreeDrive", err)
	}

	name := bottleName(dest)
	if _, statErr := os.Stat(filepath.Join(bottles, name)); !os.IsNotExist(statErr) {
		t.Fatalf("Ensure left an orphaned bottle dir at %s: %v", filepath.Join(bottles, name), statErr)
	}
}

// TestEnsureKeepsExistingBottleOnDriveFailure — обратная сторона того же
// фикса: если ensureDrive падает для УЖЕ существующего бутыля (найденного
// через Lookup), его каталог — чужие данные, и Ensure не имеет права его
// сносить, сколько бы букв дисков ни было занято.
func TestEnsureKeepsExistingBottleOnDriveFailure(t *testing.T) {
	m, _, _ := newTestManager(t)
	games := t.TempDir()
	dest := filepath.Join(games, "Demo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	created, err := m.EnsureContext(t.Context(), dest, games)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}

	// Ломаем именно букву самого бутыля так, чтобы ensureDrive не смог её
	// переставить: непустой каталог на месте симлинка не убирается Remove'ом.
	link := filepath.Join(created.Path, "dosdevices", created.Drive+":")
	if err := os.Remove(link); err != nil {
		t.Fatalf("Remove drive symlink: %v", err)
	}
	if err := os.MkdirAll(link, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(link, "keep"), []byte("x"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := m.EnsureContext(t.Context(), dest, games); err == nil {
		t.Fatal("Ensure on an existing bottle with a broken drive letter: want error")
	}

	if _, statErr := os.Stat(created.Path); statErr != nil {
		t.Fatalf("Ensure removed an existing bottle: %v", statErr)
	}
	if _, ok := m.Lookup(dest); !ok {
		t.Fatal("existing bottle disappeared from Lookup after a failed Ensure")
	}
}

func TestRemoveOnlyExactOwnedBottle(t *testing.T) {
	for _, tc := range []string{"nested install", "renamed copy", "shared bottle", "exact install"} {
		t.Run(tc, func(t *testing.T) {
			m := &Manager{BottlesDir: t.TempDir()}
			games := t.TempDir()
			key := filepath.Join(games, "Parent")
			name := bottleName(key)
			dir, dest := name, key
			t.Setenv(SharedBottleEnv, "Steam")
			switch tc {
			case "nested install":
				dest = filepath.Join(key, "Second")
			case "renamed copy":
				dir = "Backup"
			case "shared bottle":
				t.Setenv(SharedBottleEnv, name)
			}
			path := filepath.Join(m.BottlesDir, dir)
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := writeMarker(path, Bottle{Key: key, Name: name, Games: games, Drive: "t"}); err != nil {
				t.Fatal(err)
			}
			save := filepath.Join(path, "save.dat")
			if err := os.WriteFile(save, []byte("progress"), 0o600); err != nil {
				t.Fatal(err)
			}
			// No CLI is available. The fallback delete needs the same proof of ownership.
			if err := m.Remove(dest); err != nil {
				t.Fatal(err)
			}
			if tc == "exact install" {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("owned bottle left behind: %v", err)
				}
				return
			}
			if data, err := os.ReadFile(save); err != nil || string(data) != "progress" {
				t.Fatalf("another bottle lost its save: %q, %v", data, err)
			}
			if tc != "nested install" {
				if _, ok := m.Lookup(key); ok {
					t.Fatal("unsafe bottle still selectable as a private runtime")
				}
			}
		})
	}
}

func TestEnsureRefusesAnUnclaimedDirectoryBeforeCreation(t *testing.T) {
	m := &Manager{BottlesDir: t.TempDir()}
	games := t.TempDir()
	key := filepath.Join(games, "Demo")
	dir := filepath.Join(m.BottlesDir, bottleName(key))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.EnsureContext(t.Context(), key, games); !errors.Is(err, os.ErrExist) {
		t.Fatalf("unclaimed bottle went to the CLI: %v", err)
	}
}
