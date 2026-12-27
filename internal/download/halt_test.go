package download

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"

	"typhon/internal/netguard"
	"typhon/internal/settings"
	"typhon/internal/uierr"

	"github.com/anacrolix/dht/v2"
	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/storage"
)

// A client that is going away must stop carrying data before anything slow
// happens to it: the write of the parked downloads and the wait for the jobs
// that still run on it. These tests pin the order, not the end state, which
// TestLostInterfaceParksDownloadsInsteadOfFailingThem already covers.
func TestTeardownCutsTheClientOffBeforeItPersists(t *testing.T) {
	r := newNetRig(t, viaInterface)
	r.net.set(vpnIface("10.8.0.2"))
	old := r.up(t)
	r.m.addTestDownload("dl")

	var parked, cutWhenParked bool
	original := emit
	emit = func(name string, data any) {
		if d, ok := data.(Download); ok && name == EventUpdated && d.ID == "dl" && d.Status == StatusQueued {
			parked, cutWhenParked = true, old.halted()
		}
	}
	t.Cleanup(func() { emit = original })

	r.net.set()
	r.reconcile(t)

	if !parked {
		t.Fatal("the download was never parked: the test saw nothing of the persist step")
	}
	if !cutWhenParked {
		t.Fatal("the client still carried data when the parked downloads were about to be written")
	}
}

func TestTeardownCutsTheClientOffBeforeItWaitsForJobs(t *testing.T) {
	r := newNetRig(t, viaInterface)
	r.net.set(vpnIface("10.8.0.2"))
	old := r.up(t)
	r.m.addTestItem("dl", StatusVerifying)

	jobCtx, ok := r.m.beginJob(t.Context(), "dl")
	if !ok {
		t.Fatal("beginJob")
	}
	release := make(chan struct{})
	jobEnded := make(chan struct{})
	go func() {
		defer close(jobEnded)
		defer r.m.endJob("dl")
		<-jobCtx.Done()
		// A recheck that is slow to notice it was cancelled. The test context
		// ends the wait when the test is over, so a test that failed early
		// does not leave the job behind.
		select {
		case <-release:
		case <-t.Context().Done():
		}
	}()
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		<-jobEnded
	})

	// The jobs are told to stop before the cut, so their cancellation says
	// nothing about it. The park is written after the cut and before the wait
	// for the jobs: the client seen cut when it is announced was cut ahead of
	// the wait.
	parked := make(chan struct{})
	var park sync.Once
	var cutWhenParked bool
	original := emit
	emit = func(name string, data any) {
		if d, ok := data.(Download); ok && name == EventUpdated && d.ID == "dl" && d.Status == StatusQueued {
			park.Do(func() {
				cutWhenParked = old.halted()
				close(parked)
			})
		}
	}
	t.Cleanup(func() { emit = original })

	r.net.set()
	torn := make(chan struct{})
	go func() {
		defer close(torn)
		r.reconcile(t)
	}()

	await(t, parked, "the teardown to park the download")
	if !cutWhenParked {
		t.Fatal("the client still carried data while the teardown waited for a job to end")
	}
	select {
	case <-torn:
		t.Fatal("the teardown did not wait for the job")
	default:
	}
	close(release)
	await(t, torn, "the teardown to finish after the job ended")
	if !clientClosed(old) {
		t.Fatal("the old client was not closed in the end")
	}
}

func TestPauseAndHaltWithdrawRequestsForSelectedFiles(t *testing.T) {
	m := managerWithClient(t, 1)
	m.applySettings(playSettings(settings.PlayDownloadPause, 0, 0))
	mi, _ := threeFileTorrent(t)
	meta, err := m.FetchMetadata(writeTorrentFile(t, mi))
	if err != nil {
		t.Fatal(err)
	}
	d, err := m.StartDownload(meta.InfoHash, t.TempDir(), []int{1})
	if err != nil {
		t.Fatal(err)
	}
	engine := m.client.cl.Torrents()[0]
	check := func(middle torrent.PiecePriority) {
		t.Helper()
		for i, want := range []torrent.PiecePriority{torrent.PiecePriorityNone, middle, torrent.PiecePriorityNone} {
			if got := engine.Files()[i].Priority(); got != want {
				t.Errorf("engine file %d priority = %v, want %v", i, got, want)
			}
		}
	}
	check(torrent.PiecePriorityNormal)
	m.SetGamesRunning(true)
	check(torrent.PiecePriorityNone)
	m.SetGamesRunning(false)
	check(torrent.PiecePriorityNormal)
	if err := m.Pause(d.ID); err != nil {
		t.Fatal(err)
	}
	check(torrent.PiecePriorityNone)
	if err := m.Resume(d.ID); err != nil {
		t.Fatal(err)
	}
	check(torrent.PiecePriorityNormal)
	m.client.halt()
	check(torrent.PiecePriorityNone)
}

func TestHaltedClientTakesNoNewTorrents(t *testing.T) {
	cl := offlineClient(t)
	cl.halt()
	if !cl.halted() {
		t.Fatal("halt did not mark the client")
	}
	_, err := cl.addMagnet("magnet:?xt=urn:btih:a748597437835a2fd0d2e06f8edd86fee316a84d&dn=x", cl.metaDir, storageOpts{})
	if !errors.Is(err, errNetworkDown) {
		t.Fatalf("add on a halted client = %v, want errNetworkDown", err)
	}
	if n := len(cl.cl.Torrents()); n != 0 {
		t.Fatalf("%d torrents on a halted client", n)
	}
}

// TestHaltedClientCarriesNoDataEvenWhenAnEngineIsAllowedAgain is the real
// thing over loopback: after the cut, the scheduler or a job that lands late
// may still flip the gates of an engine back on, and nothing may cross. The
// control for a seeder that is not halted is TestSeedGateControlUploadsWhenAllowed.
func TestHaltedClientCarriesNoDataEvenWhenAnEngineIsAllowedAgain(t *testing.T) {
	mi, dataDir := makeSeedData(t, 1<<20)
	seedCl := offlineClient(t)
	seed, err := seedCl.addMetainfo(mi, dataDir, storageOpts{inPlace: true})
	if err != nil {
		t.Fatalf("add seeder torrent: %v", err)
	}
	t.Cleanup(seed.drop)
	await(t, seed.t.GotInfo(), "the seeder to know its metadata")
	total := seed.t.Length()
	select {
	case <-seed.t.Complete().On():
	case <-time.After(30 * time.Second):
		t.Fatalf("seeder holds %d/%d bytes, cannot test the cut", seed.t.BytesCompleted(), total)
	}

	seedCl.halt()
	seed.allowDownload()
	seed.allowUpload()

	leechCl := offlineClient(t)
	leech, err := leechCl.addMetainfo(mi, t.TempDir(), storageOpts{})
	if err != nil {
		t.Fatalf("add leecher torrent: %v", err)
	}
	t.Cleanup(leech.drop)
	await(t, leech.t.GotInfo(), "the leecher to know its metadata")
	leech.allowDownload()
	leech.setPriorities([]bool{true})
	if n := leech.t.AddClientPeer(seedCl.cl); n == 0 {
		t.Fatal("leecher could not be pointed at the seeder")
	}

	select {
	case <-leech.t.Complete().On():
	case <-time.After(3 * time.Second):
	}
	if got := leech.t.BytesCompleted(); got != 0 {
		t.Fatalf("leecher received %d/%d bytes from a halted client", got, total)
	}
	if sent := seedStats(seed).BytesWrittenData.Int64(); sent != 0 {
		t.Fatalf("a halted client sent %d bytes", sent)
	}
}

// A new route is asked for: the client of the old one must not keep working
// through the check of the new one, which can take as long as the proxy takes
// to time out.
func TestSettingsChangeTakesTheOldClientDownBeforeTheNewRouteIsProbed(t *testing.T) {
	r := newNetRig(t, viaProxy)
	first := r.up(t)

	entered, release := r.net.holdProbe()
	t.Cleanup(release)
	next := r.svc.GetSettings()
	next.ProxyPort = 1081
	if err := r.svc.SaveSettings(next); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.reconcile(t)
	}()
	await(t, entered, "the probe of the new route to start")

	if !clientClosed(first) || r.client() != nil {
		t.Fatal("the client of the old proxy is still up while the new one is probed")
	}
	r.m.mu.Lock()
	offline := r.m.offlineLocked()
	r.m.mu.Unlock()
	if !offline {
		t.Fatal("requests during the probe must be told the network is down, not that there is no client")
	}
	release()
	await(t, done, "the check of the new route to finish")

	st := r.state()
	if st.State != NetworkOK || st.Address != "127.0.0.1:1081" {
		t.Fatalf("state = %+v", st)
	}
	if p := r.builds.lastPlan(); p.pport != 1081 {
		t.Fatalf("plan = %+v", p)
	}
}

func TestSlowProbeOfAnUnchangedRouteKeepsTheClient(t *testing.T) {
	r := newNetRig(t, viaProxy)
	first := r.up(t)

	entered, release := r.net.holdProbe()
	t.Cleanup(release)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.reconcile(t)
	}()
	await(t, entered, "the probe of the unchanged route to start")
	if clientClosed(first) || r.client() != first {
		t.Fatal("a probe of the same proxy that is merely slow took the client down")
	}
	release()
	await(t, done, "the check of the unchanged route to finish")
	if r.client() != first || r.builds.built() != 1 {
		t.Fatal("an unchanged route rebuilt the client")
	}
}

func TestPlanServesSettings(t *testing.T) {
	proxy := netPlan{mode: settings.NetworkProxy, ptype: settings.ProxySOCKS5, phost: "127.0.0.1", pport: 1080, puser: "u", ppass: "p"}
	iface := netPlan{mode: settings.NetworkInterface, iface: "vpn0", index: 7}
	cases := []struct {
		name   string
		plan   netPlan
		change func(*settings.Settings)
		want   bool
	}{
		{"direct stays direct", netPlan{mode: settings.NetworkDirect}, func(s *settings.Settings) {}, true},
		{"direct to proxy", netPlan{mode: settings.NetworkDirect}, func(s *settings.Settings) { s.NetworkMode = settings.NetworkProxy }, false},
		{"proxy unchanged", proxy, func(s *settings.Settings) {}, true},
		{"proxy host", proxy, func(s *settings.Settings) { s.ProxyHost = "10.0.0.1" }, false},
		{"proxy port", proxy, func(s *settings.Settings) { s.ProxyPort = 1 }, false},
		{"proxy type", proxy, func(s *settings.Settings) { s.ProxyType = settings.ProxyHTTP }, false},
		{"proxy user", proxy, func(s *settings.Settings) { s.ProxyUsername = "other" }, false},
		{"proxy to interface", proxy, func(s *settings.Settings) { s.NetworkMode = settings.NetworkInterface }, false},
		{"interface unchanged", iface, func(s *settings.Settings) {}, true},
		{"another interface", iface, func(s *settings.Settings) { s.NetworkInterface = "tun1" }, false},
		{"the same interface in another case", iface, func(s *settings.Settings) { s.NetworkInterface = "VPN0" }, true},
		{"interface to direct", iface, func(s *settings.Settings) { s.NetworkMode = settings.NetworkDirect }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := settings.Defaults()
			cfg.NetworkMode = c.plan.mode
			cfg.NetworkInterface = c.plan.iface
			cfg.ProxyType, cfg.ProxyHost, cfg.ProxyPort, cfg.ProxyUsername = c.plan.ptype, c.plan.phost, c.plan.pport, c.plan.puser
			c.change(&cfg)
			if got := c.plan.servesSettings(cfg); got != c.want {
				t.Fatalf("servesSettings = %v, want %v", got, c.want)
			}
		})
	}
}

// A restore that is in flight when the client is cut off finds the client
// refusing work. That is the teardown talking, not a failure of the download:
// it must come back with the next client, not turn into a failed one.
func TestRestoreRefusedByAClientThatIsGoingAwayDoesNotFailTheDownload(t *testing.T) {
	const hash = "a748597437835a2fd0d2e06f8edd86fee316a84d"
	r := newNetRig(t, nil)
	cl := r.up(t)
	d := r.m.addTestItem("dl", StatusQueued)
	r.m.mu.Lock()
	d.Source = "magnet:?xt=urn:btih:" + hash + "&dn=x"
	d.InfoHash = hash
	gen := r.m.gen
	r.m.mu.Unlock()

	var failed bool
	original := emit
	emit = func(name string, data any) {
		if name == EventFailed {
			failed = true
		}
		// setStatus announces the metadata step with the lock held, which is the
		// moment the teardown of the test's story replaces the client.
		if dd, ok := data.(Download); ok && name == EventUpdated && dd.ID == "dl" && dd.Status == StatusMetadata {
			r.m.gen++
		}
	}
	t.Cleanup(func() { emit = original })

	cl.halt()
	r.m.restoreOne(t.Context(), cl, restoreJob{id: "dl", infoHash: hash, source: d.Source, dest: t.TempDir(), gen: gen})

	if failed || r.m.statusOf(t, "dl") == StatusFailed {
		t.Fatalf("a restore refused by a halted client failed the download: %+v", mustGet(t, r.m, "dl"))
	}
}

type guardedPlan struct {
	name string
	plan func(t *testing.T) netPlan
	dht  bool
}

func guardedClient(t *testing.T, plan netPlan) (*client, *torrent.ClientConfig) {
	t.Helper()
	allowLoopbackDestinations(t)
	var cfg *torrent.ClientConfig
	orig := openTorrentClient
	t.Cleanup(func() { openTorrentClient = orig })
	openTorrentClient = func(tc *torrent.ClientConfig) (*torrent.Client, error) {
		cfg = tc
		return openOnRandomPort(orig, tc)
	}
	c, err := newClient(t.Context(), settings.Defaults(), t.TempDir(), storage.NewMapPieceCompletion(), plan)
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	t.Cleanup(c.close)
	return c, cfg
}

func guardedPlans() []guardedPlan {
	return []guardedPlan{
		{"direct", func(*testing.T) netPlan { return netPlan{mode: settings.NetworkDirect} }, false},
		{"interface", func(*testing.T) netPlan {
			return netPlan{mode: settings.NetworkInterface, iface: "test", index: 7, ip4: netip.MustParseAddr("127.0.0.1")}
		}, true},
		{"proxy", func(t *testing.T) netPlan { return socksPlan(t, startSOCKS(t, &socksServer{}), "", "") }, false},
	}
}

// After the cut nothing the old client owns may announce: a tracker or the
// DHT would still show the address of a route that is being given up.
func TestHaltedClientRefusesEveryAnnounceChannel(t *testing.T) {
	for _, c := range guardedPlans() {
		t.Run(c.name, func(t *testing.T) {
			cl, cfg := guardedClient(t, c.plan(t))
			cl.halt()

			if cfg.TrackerDialContext == nil || cfg.TrackerListenPacket == nil || cfg.MetainfoSourcesMerger == nil || cfg.ConfigureAnacrolixDhtServer == nil {
				t.Fatal("a hook that carries announces is missing, so nothing can refuse it")
			}
			if _, err := cfg.TrackerDialContext(t.Context(), "tcp", "127.0.0.1:1"); !errors.Is(err, errNetworkDown) {
				t.Errorf("tracker dial after halt = %v, want errNetworkDown", err)
			}
			if cfg.HTTPDialContext != nil {
				if _, err := cfg.HTTPDialContext(t.Context(), "tcp", "127.0.0.1:1"); !errors.Is(err, errNetworkDown) {
					t.Errorf("http dial after halt = %v, want errNetworkDown", err)
				}
			}
			pc, err := cfg.TrackerListenPacket("udp4", ":0")
			if err != nil {
				t.Fatalf("udp tracker socket after halt: %v: the library panics when this hook fails", err)
			}
			t.Cleanup(func() { closeQuietly(pc) })
			if _, err := pc.WriteTo([]byte("announce"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}); err == nil {
				t.Error("a udp tracker socket sent a packet after halt")
			}
			if err := cfg.MetainfoSourcesMerger(nil, nil); !errors.Is(err, errNetworkDown) {
				t.Errorf("metainfo source merge after halt = %v, want errNetworkDown", err)
			}

			dhtConn, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { closeQuietly(dhtConn) })
			dc := dht.ServerConfig{Conn: dhtConn}
			cfg.ConfigureAnacrolixDhtServer(&dc)
			if _, err := dc.Conn.WriteTo([]byte("query"), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9}); err == nil {
				t.Error("the DHT sent a packet after halt")
			}
			if c.dht {
				if _, err := cfg.DhtStartingNodes("udp")(); !errors.Is(err, errNetworkDown) {
					t.Errorf("DHT bootstrap after halt = %v, want errNetworkDown", err)
				}
			}
		})
	}
}

// The sockets that were open before the cut are the ones that matter: a
// tracker connection is kept alive and reused without another dial.
func TestHaltCutsTrackerSocketsThatWereOpenBeforeIt(t *testing.T) {
	cl, cfg := guardedClient(t, netPlan{mode: settings.NetworkDirect})
	if cfg.TrackerDialContext == nil || cfg.TrackerListenPacket == nil || cfg.ConfigureAnacrolixDhtServer == nil {
		t.Fatal("a hook that carries announces is missing, so nothing can cut its sockets")
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeQuietly(ln) })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				logged(io.Copy(io.Discard, conn))
				closeQuietly(conn)
			}()
		}
	}()
	target, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeQuietly(target) })

	conn, err := cfg.TrackerDialContext(t.Context(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("tracker dial before halt: %v", err)
	}
	t.Cleanup(func() { closeQuietly(conn) })
	pc, err := cfg.TrackerListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeQuietly(pc) })
	dhtConn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeQuietly(dhtConn) })
	dc := dht.ServerConfig{Conn: dhtConn}
	cfg.ConfigureAnacrolixDhtServer(&dc)

	if _, err := conn.Write([]byte("GET")); err != nil {
		t.Fatalf("tracker write before halt: %v", err)
	}
	if _, err := pc.WriteTo([]byte("announce"), target.LocalAddr()); err != nil {
		t.Fatalf("udp tracker write before halt: %v", err)
	}
	if _, err := dc.Conn.WriteTo([]byte("query"), target.LocalAddr()); err != nil {
		t.Fatalf("DHT write before halt: %v", err)
	}

	cl.halt()

	if _, err := conn.Write([]byte("GET")); !errors.Is(err, errNetworkDown) {
		t.Errorf("tracker write after halt = %v, want errNetworkDown", err)
	}
	if _, err := pc.WriteTo([]byte("announce"), target.LocalAddr()); !errors.Is(err, errNetworkDown) {
		t.Errorf("udp tracker write after halt = %v, want errNetworkDown", err)
	}
	if _, err := dc.Conn.WriteTo([]byte("query"), target.LocalAddr()); !errors.Is(err, errNetworkDown) {
		t.Errorf("DHT write after halt = %v, want errNetworkDown", err)
	}
}

func TestHaltStopsTheRetryOfLostTrackers(t *testing.T) {
	cl := offlineClient(t)
	cl.later = newRetrier(t.Context())
	cl.halt()
	if cl.later.ctx.Err() == nil {
		t.Fatal("a halted client goes on resolving the names of its trackers")
	}
}

func TestRouteChangeShowsTheCheckNotTheOldRoute(t *testing.T) {
	r := newNetRig(t, viaProxy)
	log := recordEmits(t)
	r.up(t)
	if st := r.state(); st.State != NetworkOK || st.Address != "127.0.0.1:1080" {
		t.Fatalf("no route to start from: %+v", st)
	}

	entered, release := r.net.holdProbe()
	t.Cleanup(release)
	next := r.svc.GetSettings()
	next.ProxyPort = 1081
	if err := r.svc.SaveSettings(next); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.reconcile(t)
	}()
	await(t, entered, "the probe of the new route to start")

	st := r.state()
	if st.State == NetworkOK || st.Address != "" {
		t.Fatalf("state while the new route is probed = %+v, the old route is still shown as working", st)
	}
	if st.Code != "download.network_checking" || st.Mode != settings.NetworkProxy {
		t.Fatalf("state while the new route is probed = %+v, want the check state", st)
	}
	r.m.mu.Lock()
	active := r.m.netActive
	r.m.mu.Unlock()
	if active != nil {
		t.Fatalf("netActive = %+v while no client runs", active)
	}
	if _, err := r.m.FetchMetadata("magnet:?xt=urn:btih:a748597437835a2fd0d2e06f8edd86fee316a84d"); uierr.Code(err) != "download.network_checking" {
		t.Fatalf("FetchMetadata while the new route is probed = %v, want the check code", err)
	}
	if _, err := r.m.StartDownloadFrom("a748597437835a2fd0d2e06f8edd86fee316a84d", t.TempDir(), nil, Origin{}); uierr.Code(err) != "download.network_checking" {
		t.Fatalf("StartDownloadFrom while the new route is probed = %v, want the check code", err)
	}
	events := log.networks()
	if last := events[len(events)-1]; last.State != NetworkDown {
		t.Fatalf("the window was last told %+v, want the check state", last)
	}
	release()
	await(t, done, "the check of the new route to finish")
	if st := r.state(); st.State != NetworkOK || st.Address != "127.0.0.1:1081" {
		t.Fatalf("state after the probe = %+v", st)
	}
}

// The teardown has finished by the time a late restore of the old client gets
// to announce that it looks for metadata: nobody is left to move the download
// out of that status.
func TestRestoreOfAGoneClientLeavesTheStatusAlone(t *testing.T) {
	const hash = "a748597437835a2fd0d2e06f8edd86fee316a84d"
	r := newNetRig(t, nil)
	cl := r.up(t)
	d := r.m.addTestItem("dl", StatusQueued)
	r.m.mu.Lock()
	d.Source = "magnet:?xt=urn:btih:" + hash + "&dn=x"
	d.InfoHash = hash
	gen := r.m.gen
	r.m.gen++
	r.m.mu.Unlock()
	cl.halt()

	_, err := r.m.reattach(t.Context(), cl, restoreJob{id: "dl", infoHash: hash, source: d.Source, dest: t.TempDir(), gen: gen})
	if err == nil {
		t.Fatal("a restore for a client that is gone succeeded")
	}
	if st := r.m.statusOf(t, "dl"); st != StatusQueued {
		t.Fatalf("status = %q, want the download left queued for the next client", st)
	}
}

// allowLoopbackDestinations lets the tracker and webseed guard reach the
// loopback servers these tests stand up; every other refused range stays
// refused so the halt checks still exercise the real dial path.
func allowLoopbackDestinations(t *testing.T) {
	t.Helper()
	orig := destinationBlocked
	t.Cleanup(func() { destinationBlocked = orig })
	destinationBlocked = func(addr netip.Addr) bool {
		return !addr.Unmap().IsLoopback() && netguard.BlockedAddr(addr)
	}
}
