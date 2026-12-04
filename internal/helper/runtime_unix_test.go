//go:build !windows

package helper

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/SisyphusSQ/codex-pulse/internal/app"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
)

func TestRunStartsWithExplicitIsolatedPaths(t *testing.T) {
	root, err := os.MkdirTemp("/private/tmp", "cp-helper-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dataDirectory := filepath.Join(root, "data")
	if err := os.Mkdir(dataDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	codexHome := filepath.Join(root, "codex-home")
	for _, directory := range []string{
		codexHome,
		filepath.Join(codexHome, "sessions"),
		filepath.Join(codexHome, "archived_sessions"),
	} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	preferencesPath := filepath.Join(root, "preferences.json")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	authFD, err := unix.Dup(int(reader.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, RuntimeConfig{
			SocketPath:       filepath.Join(root, "core.sock"),
			AuthFD:           uintptr(authFD),
			HelperVersion:    "test",
			DatabasePath:     filepath.Join(dataDirectory, "codex-pulse.db"),
			PreferencesPath:  preferencesPath,
			DefaultCodexHome: codexHome,
		})
	}()
	if err := writeAuthTokenForTest(writer, "abcdefghijklmnopqrstuvwxyzABCDEF0123456789_-token"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(root, "core.sock")); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Run() exited before socket was ready: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("Run() did not create socket")
		}
		time.Sleep(10 * time.Millisecond)
	}
	preferenceStore, err := preferences.NewFileStore(preferencesPath)
	if err != nil {
		t.Fatalf("NewFileStore() error = %v", err)
	}
	snapshot, err := preferenceStore.LoadPreferences(t.Context())
	if err != nil {
		t.Fatalf("LoadPreferences() error = %v", err)
	}
	metadata, err := logsource.NewHomeProbe().Probe(t.Context(), codexHome)
	if err != nil {
		t.Fatalf("Probe() error = %v", err)
	}
	if snapshot.CodexHome.Source.Path != metadata.Path ||
		snapshot.CodexHome.Source.DeviceID != metadata.DeviceID ||
		snapshot.CodexHome.Source.Inode != metadata.Inode {
		t.Fatalf("automatic Home = %#v, want %#v", snapshot.CodexHome.Source, metadata)
	}
	if !snapshot.Online.QuotaEnabled || !snapshot.Online.ResetCreditsEnabled {
		t.Fatalf("automatic online defaults = %#v, want enabled", snapshot.Online)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run() did not stop after cancellation")
	}
}

type helperAppStub struct {
	broker  *core.InvalidationBroker
	stopCh  chan string
	closed  chan struct{}
	closeMu sync.Mutex
	isClose bool
}

func (s *helperAppStub) Service() *core.Service                        { return nil }
func (s *helperAppStub) Broker() *core.InvalidationBroker              { return s.broker }
func (s *helperAppStub) Recovery() core.MigrationRecoveryService       { return nil }
func (s *helperAppStub) NotifyLifecycle(context.Context, string) error { return nil }
func (s *helperAppStub) RequestShutdown(string) bool                   { return true }
func (s *helperAppStub) StopRequested() <-chan string                  { return s.stopCh }
func (s *helperAppStub) Close(context.Context) error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if !s.isClose {
		s.isClose = true
		close(s.closed)
	}
	return nil
}

func TestRunDoesNotExposeSocketBeforeAppOpenCompletes(t *testing.T) {
	root, err := os.MkdirTemp("/private/tmp", "cp-helper-order-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(root, "core.sock")

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	authFD, err := unix.Dup(int(reader.Fd()))
	if err != nil {
		t.Fatal(err)
	}

	openStarted := make(chan struct{})
	releaseOpen := make(chan struct{})
	listenCalled := make(chan struct{})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runWithHooks(ctx, RuntimeConfig{
			SocketPath:       socketPath,
			AuthFD:           uintptr(authFD),
			HelperVersion:    "test",
			RuntimeDirectory: root,
		}, runtimeHooks{
			openApp: func(_ context.Context, cfg app.Config) (helperApplication, error) {
				close(openStarted)
				<-releaseOpen
				return &helperAppStub{
					broker: cfg.Broker,
					stopCh: make(chan string),
					closed: make(chan struct{}),
				}, nil
			},
			listen: func(cfg RuntimeConfig) (net.Listener, func() error, error) {
				close(listenCalled)
				return listenEndpoint(cfg)
			},
		})
	}()
	if err := writeAuthTokenForTest(writer, "abcdefghijklmnopqrstuvwxyzABCDEF0123456789_-token"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-openStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("openApp was not entered")
	}

	// While app.Open is still in progress, listenEndpoint must not be called and socket must not exist.
	select {
	case <-listenCalled:
		t.Fatal("listenEndpoint was called before app.Open completed")
	case <-time.After(50 * time.Millisecond):
	}
	if _, err := os.Stat(socketPath); !os.IsNotExist(err) {
		t.Fatalf("socket existed before app.Open completed: stat err = %v", err)
	}

	close(releaseOpen)
	select {
	case <-listenCalled:
	case err := <-done:
		t.Fatalf("runWithHooks exited before listen: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("listenEndpoint was not called after app.Open completed")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runWithHooks() error = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("runWithHooks did not exit after cancel")
	}
}

func TestRunClosesApplicationAndBrokerWhenListenFails(t *testing.T) {
	root, err := os.MkdirTemp("/private/tmp", "cp-helper-listen-fail-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	authFD, err := unix.Dup(int(reader.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeAuthTokenForTest(writer, "abcdefghijklmnopqrstuvwxyzABCDEF0123456789_-token"); err != nil {
		t.Fatal(err)
	}

	listenErr := errors.New("simulated listen failure")
	var opened *helperAppStub
	err = runWithHooks(t.Context(), RuntimeConfig{
		SocketPath:       filepath.Join(root, "core.sock"),
		AuthFD:           uintptr(authFD),
		HelperVersion:    "test",
		RuntimeDirectory: root,
	}, runtimeHooks{
		openApp: func(_ context.Context, cfg app.Config) (helperApplication, error) {
			opened = &helperAppStub{
				broker: cfg.Broker,
				stopCh: make(chan string),
				closed: make(chan struct{}),
			}
			return opened, nil
		},
		listen: func(RuntimeConfig) (net.Listener, func() error, error) {
			return nil, nil, listenErr
		},
	})
	if !errors.Is(err, listenErr) {
		t.Fatalf("runWithHooks() error = %v, want %v", err, listenErr)
	}
	if opened == nil {
		t.Fatal("openApp was not called")
	}
	select {
	case <-opened.closed:
	default:
		t.Fatal("application.Close was not called when listen failed")
	}
	if _, _, subErr := opened.broker.Subscribe(t.Context(), nil, 0); !errors.Is(subErr, core.ErrInvalidation) {
		t.Fatalf("broker was not closed when listen failed: Subscribe err = %v", subErr)
	}
}
