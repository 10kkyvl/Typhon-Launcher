package instance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeAPI struct {
	first      bool
	claimErr   error
	running    bool
	runningErr error
	appearsAt  int
	findCalls  int
	findErr    error
	timeouts   int
	sendErr    error
	sends      int
	delivered  int
	sentID     uintptr
	sentData   string
	asked      []string
	askedTitle string
	// quitting: window 77 answers that its launcher is quitting.
	quitting bool
	// exitsAt: the launcher holding the early mutex is gone from this claim on.
	exitsAt int
	claims  int
	// successorAt: from this lookup on window 78, of a launcher that became
	// first meanwhile, is the one found.
	successorAt int
	sentTo      []uintptr
}

const (
	oldWindow       uintptr = 77
	successorWindow uintptr = 78
)

func (f *fakeAPI) Claim(name string) (bool, error) {
	f.asked = append(f.asked, name)
	f.claims++
	if f.exitsAt > 0 && f.claims >= f.exitsAt {
		return true, f.claimErr
	}
	return f.first, f.claimErr
}

func (f *fakeAPI) MutexExists(name string) (bool, error) {
	f.asked = append(f.asked, name)
	return f.running, f.runningErr
}

func (f *fakeAPI) FindWindow(class, title string) (uintptr, error) {
	f.asked = append(f.asked, class)
	f.askedTitle = title
	f.findCalls++
	if f.findErr != nil {
		return 0, f.findErr
	}
	if f.successorAt > 0 && f.findCalls >= f.successorAt {
		return successorWindow, nil
	}
	if f.appearsAt > 0 && f.findCalls >= f.appearsAt {
		return oldWindow, nil
	}
	return 0, nil
}

func (f *fakeAPI) Send(window uintptr, dataID uintptr, payload string) error {
	f.sends++
	f.sentTo = append(f.sentTo, window)
	if f.sends <= f.timeouts {
		return ErrSendTimeout
	}
	if f.quitting && window == oldWindow {
		return ErrQuitting
	}
	if f.sendErr != nil {
		return f.sendErr
	}
	f.delivered++
	f.sentID, f.sentData = dataID, payload
	return nil
}

type clock struct {
	waited time.Duration
	err    error
}

func (c *clock) wait(_ context.Context, d time.Duration) error {
	c.waited += d
	return c.err
}

func TestForward(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name          string
		api           fakeAPI
		clock         clock
		id            string
		want          bool
		wantErr       error
		wantDelivered int
		minWaited     time.Duration
	}{
		{name: "first instance starts normally", api: fakeAPI{first: true}, id: "a"},
		{name: "first instance of an older launcher holds only the wails mutex", api: fakeAPI{first: true, running: true, appearsAt: 1}, id: "a", want: true, wantDelivered: 1},
		{name: "early mutex held and window found", api: fakeAPI{appearsAt: 1}, id: "a", want: true, wantDelivered: 1},
		{name: "window appears while the first instance starts", api: fakeAPI{appearsAt: 200}, id: "a", want: true, wantDelivered: 1, minWaited: 199 * pollEvery},
		{name: "window never appears", api: fakeAPI{}, id: "a", wantErr: ErrNotTaken, minWaited: deadline},
		{name: "claim error", api: fakeAPI{claimErr: boom}, id: "a", wantErr: boom},
		{name: "wails mutex lookup error", api: fakeAPI{first: true, runningErr: boom}, id: "a", wantErr: boom},
		{name: "window lookup error", api: fakeAPI{findErr: boom}, id: "a", wantErr: boom},
		{name: "send error is final", api: fakeAPI{appearsAt: 1, sendErr: boom}, id: "a", wantErr: boom},
		{name: "send timeouts are retried and delivered once", api: fakeAPI{appearsAt: 1, timeouts: 3}, id: "a", want: true, wantDelivered: 1},
		{name: "send timeouts until the deadline", api: fakeAPI{appearsAt: 1, timeouts: 1000}, id: "a", wantErr: ErrNotTaken},
		{name: "empty id", id: "", wantErr: ErrNoID},
		{name: "cancelled while waiting", api: fakeAPI{}, clock: clock{err: context.Canceled}, id: "a", wantErr: context.Canceled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := forward(t.Context(), &tc.api, tc.clock.wait, tc.id, []string{"typhon.exe", "--open", "library"}, `C:work`)
			if got.Delivered != tc.want {
				t.Fatalf("forwarded = %v, want %v", got, tc.want)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if tc.api.delivered != tc.wantDelivered {
				t.Fatalf("delivered = %d, want %d", tc.api.delivered, tc.wantDelivered)
			}
			if tc.clock.waited < tc.minWaited {
				t.Fatalf("waited %v, want at least %v", tc.clock.waited, tc.minWaited)
			}
		})
	}
}

func TestForwardSendsWailsPayload(t *testing.T) {
	api := &fakeAPI{appearsAt: 1}
	c := &clock{}
	args := []string{"typhon.exe", "--play", "g1"}
	if _, err := forward(t.Context(), api, c.wait, "com.typhon.launcher", args, `C:\work`); err != nil {
		t.Fatal(err)
	}
	if api.sentID != 1542 {
		t.Fatalf("data id = %d, want 1542", api.sentID)
	}
	var got struct {
		Args       []string `json:"args"`
		WorkingDir string   `json:"workingDir"`
	}
	if err := json.Unmarshal([]byte(api.sentData), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Args) != 3 || got.Args[2] != "g1" || got.WorkingDir != `C:\work` {
		t.Fatalf("payload = %s", api.sentData)
	}
	if api.asked[0] != "typhon-com.typhon.launcher-early" || api.asked[1] != "typhon-com.typhon.launcher-handoff" || api.askedTitle != "typhon-com.typhon.launcher-handoff" {
		t.Fatalf("names = %v %q", api.asked, api.askedTitle)
	}
}

func TestForwardToAnOlderLauncherUsesTheWailsWindow(t *testing.T) {
	api := &fakeAPI{first: true, running: true, appearsAt: 1}
	c := &clock{}
	if _, err := forward(t.Context(), api, c.wait, "com.typhon.launcher", []string{"typhon.exe"}, ""); err != nil {
		t.Fatal(err)
	}
	if api.asked[2] != "wails-app-com.typhon.launcher-sic" || api.askedTitle != "wails-app-com.typhon.launcher-siw" {
		t.Fatalf("names = %v %q", api.asked, api.askedTitle)
	}
}

func TestDispatcherKeepsOrderAndDrainsOnClose(t *testing.T) {
	var mu sync.Mutex
	var got []string
	d := newDispatcher(func(args []string) {
		mu.Lock()
		got = append(got, args[0])
		mu.Unlock()
	})
	for _, v := range []string{"a", "b", "c", "d", "e"} {
		d.push([]string{v})
	}
	d.close()
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(got, "") != "abcde" {
		t.Fatalf("got %v", got)
	}
}

func wailsSource(t *testing.T, rel string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-f", "{{.Dir}}", "github.com/wailsapp/wails/v3").Output()
	if err != nil {
		t.Fatalf("locate the wails module: %v", err)
	}
	dir := strings.TrimSpace(string(out))
	if dir == "" {
		t.Fatal("the wails module is not in the module cache: run go mod download")
	}
	data, err := os.ReadFile(dir + "/" + rel)
	if err != nil {
		t.Fatalf("read wails source: %v", err)
	}
	return string(data)
}

func TestProtocolMatchesWails(t *testing.T) {
	lock := wailsSource(t, "pkg/application/single_instance_windows.go")
	for name, re := range map[string]string{
		namePrefix:   `id := "` + regexp.QuoteMeta(namePrefix) + `" \+ uniqueID`,
		classSuffix:  `l\.className = id \+ "` + regexp.QuoteMeta(classSuffix) + `"`,
		windowSuffix: `l\.windowName = id \+ "` + regexp.QuoteMeta(windowSuffix) + `"`,
		mutexSuffix:  `mutexName := id \+ "` + regexp.QuoteMeta(mutexSuffix) + `"`,
	} {
		if !regexp.MustCompile(re).MatchString(lock) {
			t.Errorf("wails no longer builds %q the way internal/instance does", name)
		}
	}
	data := wailsSource(t, "pkg/application/single_instance.go")
	for _, field := range []string{`json:"args"`, `json:"workingDir"`} {
		if !strings.Contains(data, field) {
			t.Errorf("wails SecondInstanceData lost %s", field)
		}
	}
	m := regexp.MustCompile(`WMCOPYDATA_SINGLE_INSTANCE_DATA\s*=\s*(\d+)`).FindStringSubmatch(wailsSource(t, "pkg/w32/window.go"))
	if m == nil {
		t.Fatal("wails no longer defines WMCOPYDATA_SINGLE_INSTANCE_DATA")
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		t.Fatal(err)
	}
	if n != copyDataID {
		t.Errorf("wails copy data id = %d, internal/instance uses %d", n, copyDataID)
	}
}

func TestForwardWaitsForAQuittingLauncherThenStartsFirst(t *testing.T) {
	api := &fakeAPI{appearsAt: 1, quitting: true, exitsAt: 40}
	c := &clock{}
	got, err := forward(t.Context(), api, c.wait, "a", []string{"typhon.exe", "--play", "g1"}, "")
	if err != nil {
		t.Fatalf("forward err = %v", err)
	}
	if got.Delivered {
		t.Fatal("a launch refused by a quitting launcher counted as delivered")
	}
	if api.delivered != 0 {
		t.Fatalf("delivered = %d, want 0", api.delivered)
	}
	if api.claims != 40 {
		t.Fatalf("claimed %d times, want to wait until the claim the old launcher released (40)", api.claims)
	}
	if got.Waited <= 0 || got.Waited != c.waited {
		t.Fatalf("Waited = %v, the clock ran %v", got.Waited, c.waited)
	}
	for _, w := range api.sentTo[1:] {
		if w == oldWindow {
			t.Fatalf("sent again to the window that refused: %v", api.sentTo)
		}
	}
}

func TestForwardGivesUpWhenTheQuittingLauncherNeverExits(t *testing.T) {
	api := &fakeAPI{appearsAt: 1, quitting: true}
	c := &clock{}
	got, err := forward(t.Context(), api, c.wait, "a", []string{"typhon.exe"}, "")
	if !errors.Is(err, ErrQuitTimeout) {
		t.Fatalf("err = %v, want ErrQuitTimeout", err)
	}
	if got.Delivered || api.delivered != 0 {
		t.Fatalf("forward = %+v, delivered %d; want nothing delivered", got, api.delivered)
	}
	if c.waited < deadline || c.waited > deadline+pollEvery {
		t.Fatalf("waited %v, want the hand-over deadline %v", c.waited, deadline)
	}
	if got.Waited != c.waited || !strings.Contains(err.Error(), c.waited.String()) {
		t.Fatalf("Waited = %v, err %q; want both to say %v", got.Waited, err, c.waited)
	}
}

func TestForwardBehindAnotherWaiterHandsOverToIt(t *testing.T) {
	api := &fakeAPI{appearsAt: 1, quitting: true, successorAt: 30}
	c := &clock{}
	got, err := forward(t.Context(), api, c.wait, "a", []string{"typhon.exe", "typhon://game/g1"}, "")
	if err != nil {
		t.Fatalf("forward err = %v", err)
	}
	if !got.Delivered || api.delivered != 1 || api.sentTo[len(api.sentTo)-1] != successorWindow {
		t.Fatalf("forward = %+v, sent to %v; want the launch delivered to the launcher that became first", got, api.sentTo)
	}
}

func TestForwardCancelledWhileWaitingForAQuittingLauncher(t *testing.T) {
	api := &fakeAPI{appearsAt: 1, quitting: true}
	c := &clock{err: context.Canceled}
	if _, err := forward(t.Context(), api, c.wait, "a", []string{"typhon.exe"}, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestQuittingDispatcherRefusesLaunches(t *testing.T) {
	got := make(chan string, 4)
	d := newDispatcher(func(args []string) { got <- args[0] })
	if !d.offer([]string{"before"}) {
		t.Fatal("a running dispatcher refused a launch")
	}
	d.refuse()
	if d.offer([]string{"after"}) {
		t.Fatal("a quitting dispatcher took a launch it will never act on")
	}
	d.close()
	close(got)
	var seen []string
	for v := range got {
		seen = append(seen, v)
	}
	if strings.Join(seen, ",") != "before" {
		t.Fatalf("sink got %v, want only the launch offered before quitting", seen)
	}
}
