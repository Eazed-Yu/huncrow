package lsp

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func fakeProgress(token, value string) rpcMessage {
	return fakeNotice("$/progress", `{"token":`+token+`,"value":`+value+`}`)
}

func TestLSPWorkDoneProgress(t *testing.T) {
	var reports []rpcMessage
	for percentage := 1; percentage <= 24; percentage++ {
		reports = append(reports, fakeProgress(`7`, fmt.Sprintf(`{"kind":"report","percentage":%d}`, percentage)))
	}
	reports = append(reports, fakeProgress(`7`, `{"kind":"report","message":"latest"}`))
	m, path, _ := startEventServer(t, fakeConfig{QueryEvents: [][]rpcMessage{
		{fakeProgress(`7`, `{"kind":"begin","title":"Indexing"}`)},
		{fakeProgress(`"7"`, `{"kind":"report","percentage":99}`)},
		{fakeProgress(`"7"`, `{"kind":"end"}`)},
		reports,
		{fakeProgress(`7`, `{"kind":"end","message":"Done"}`)},
	}})
	changes := make(chan ServerStatus, 64)
	m.OnStatus(func(status []ServerStatus) {
		_ = m.Status()
		changes <- status[0]
	})

	queryEventServer(t, m, path)
	begin := []Progress{{Title: "Indexing", Percentage: -1}}
	assertImmediateProgress(t, m, changes, begin)
	assertProgressSnapshot(t, m, begin)[0].Title = "caller changed snapshot"
	assertProgressSnapshot(t, m, begin)
	for range 2 {
		queryEventServer(t, m, path)
		assertProgressSnapshot(t, m, begin)
	}
	syncServerCallbacks(t, m)
	if len(changes) != 0 {
		t.Fatal("received progress callback for unknown token")
	}

	started := time.Now()
	queryEventServer(t, m, path)
	latest := []Progress{{Title: "Indexing", Message: "latest", Percentage: 24}}
	for count := 1; ; count++ {
		progress := receiveServerEvent(t, changes).Progress
		if len(progress) != 1 || progress[0].Title != "Indexing" {
			t.Fatalf("report changed the active title or number of items: %+v", progress)
		}
		if slices.Equal(progress, latest) {
			if elapsed := time.Since(started); count > 1+int(elapsed/(200*time.Millisecond)) {
				t.Errorf("received %d report callbacks in %v", count, elapsed)
			}
			break
		}
	}
	assertProgressSnapshot(t, m, latest)
	queryEventServer(t, m, path)
	assertImmediateProgress(t, m, changes, nil)
	assertProgressSnapshot(t, m, nil)
}

func TestLSPWorkDoneProgressBounds(t *testing.T) {
	var batch []rpcMessage
	want := make([]Progress, 17)
	for i := range want {
		title := fmt.Sprintf("job %d", i)
		expectedTitle := title
		if i == 16 {
			title = strings.Repeat("界", 220)
			expectedTitle = strings.Repeat("界", 200)
		}
		batch = append(batch, fakeProgress(fmt.Sprint(i), fmt.Sprintf(`{"kind":"begin","title":%q,"percentage":0}`, title)))
		want[i] = Progress{Title: expectedTitle, Percentage: 0}
	}
	batch = append(batch, fakeProgress(`0`, `{"kind":"report","message":"ignored","percentage":99}`))
	m, path, _ := startEventServer(t, fakeConfig{QueryEvents: [][]rpcMessage{batch}})
	queryEventServer(t, m, path)
	assertProgressSnapshot(t, m, want[1:])
}

func TestLSPWorkDoneProgressClearsWithServer(t *testing.T) {
	m, path, _ := startEventServer(t, fakeConfig{
		CrashAt: 2, CrashFirstOnly: true,
		QueryEvents: [][]rpcMessage{{fakeProgress(`"scan"`, `{"kind":"begin","title":"Indexing"}`)}},
	})
	want := []Progress{{Title: "Indexing", Percentage: -1}}
	crashes := make(chan ServerStatus, 1)
	m.OnStatus(func(status []ServerStatus) {
		if status[0].State == Starting && status[0].Err != "" {
			crashes <- status[0]
		}
	})
	queryEventServer(t, m, path)
	assertProgressSnapshot(t, m, want)
	ctx, cancel := eventServerContext(t)
	defer cancel()
	if _, err := m.Hover(ctx, path, 0); err == nil || ctx.Err() != nil {
		t.Fatalf("hover error = %v, context error = %v, want process crash", err, ctx.Err())
	}
	if status := receiveServerEvent(t, crashes); len(status.Progress) != 0 {
		t.Fatalf("crash status retained progress: %+v", status)
	}
	managerReady(t, m)
	assertProgressSnapshot(t, m, nil)

	queryEventServer(t, m, path)
	assertProgressSnapshot(t, m, want)
	if err := m.Restart("fake"); err != nil {
		t.Fatal(err)
	}
	assertProgressSnapshot(t, m, nil)
	managerReady(t, m)
	queryEventServer(t, m, path)
	assertProgressSnapshot(t, m, want)
	shutdown, cancelShutdown := eventServerContext(t)
	defer cancelShutdown()
	if err := m.Shutdown(shutdown); err != nil {
		t.Fatal(err)
	}
	assertProgressSnapshot(t, m, nil)
}

func TestLSPProgressThrottleAcrossServers(t *testing.T) {
	root := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		m := NewManager(root, nil, []ServerSpec{
			{Name: "first", Command: []string{"fake"}},
			{Name: "second", Command: []string{"fake"}},
		})
		defer m.Shutdown(context.Background())
		first, second := m.servers[0], m.servers[1]
		m.mu.Lock()
		first.activeSession, second.activeSession = &serverSession{}, &serverSession{}
		m.mu.Unlock()

		changes := make(chan []ServerStatus, 8)
		m.OnStatus(func(status []ServerStatus) { changes <- status })
		begin := fakeProgress(`1`, `{"kind":"begin","title":"Indexing"}`)
		report := fakeProgress(`1`, `{"kind":"report","percentage":50}`)
		m.notification(first, first.activeSession, begin.Method, begin.Params)
		receiveServerEvent(t, changes)
		m.notification(first, first.activeSession, report.Method, report.Params)
		m.notification(second, second.activeSession, begin.Method, begin.Params)
		status := receiveServerEvent(t, changes)
		if len(status[0].Progress) != 1 || status[0].Progress[0].Percentage != -1 || len(status[1].Progress) != 1 {
			t.Fatalf("unrelated begin published the pending report: %+v", status)
		}
		assertProgressSnapshot(t, m, []Progress{{Title: "Indexing", Percentage: 50}})

		time.Sleep(200*time.Millisecond - time.Nanosecond)
		synctest.Wait()
		if len(changes) != 0 {
			t.Fatal("pending report was published before 200 ms")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if len(changes) != 1 {
			t.Fatalf("got %d pending report callbacks at 200 ms, want 1", len(changes))
		}
		status = <-changes
		if len(status[0].Progress) != 1 || status[0].Progress[0].Percentage != 50 {
			t.Fatalf("pending report callback = %+v", status)
		}
	})
}

func assertImmediateProgress(t *testing.T, m *Manager, changes <-chan ServerStatus, want []Progress) {
	t.Helper()
	syncServerCallbacks(t, m)
	select {
	case status := <-changes:
		if !slices.Equal(status.Progress, want) {
			t.Fatalf("progress callback = %+v, want %+v", status.Progress, want)
		}
		if len(status.Progress) != 0 {
			status.Progress[0].Title = "callback changed snapshot"
		}
	default:
		t.Fatalf("missing immediate progress callback for %+v", want)
	}
}

func assertProgressSnapshot(t *testing.T, m *Manager, want []Progress) []Progress {
	t.Helper()
	got := m.Status()[0].Progress
	if !slices.Equal(got, want) {
		t.Fatalf("status progress = %+v, want %+v", got, want)
	}
	return got
}
