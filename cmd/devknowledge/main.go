package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"devknowledge/internal/appdata"
	"devknowledge/internal/config"
	"devknowledge/internal/httpapi"
	"devknowledge/internal/indexstore"
	"devknowledge/internal/service"
	"devknowledge/migrations"
	"devknowledge/web"

	"github.com/gin-gonic/gin"
)

var workspacePathProbe = service.ProbeWorkspacePaths
var workspaceProfileProbe = service.ProbeWorkspaceProfile

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(ctx, os.Args[1:], os.Stdout, log); err != nil {
		log.Error(err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer, log *slog.Logger) error {
	const usage = "usage: devknowledge serve | devknowledge migrate up | devknowledge migrate status | devknowledge reindex [--workspace <id>] | devknowledge version"
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "version":
		if len(args) != 1 {
			return errors.New(usage)
		}
		version := "devel"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			version = info.Main.Version
		}
		return json.NewEncoder(out).Encode(struct {
			Version       string `json:"version"`
			SchemaVersion int    `json:"schemaVersion"`
		}{version, migrations.LatestVersion})
	case "reindex":
		if len(args) != 1 && (len(args) != 3 || args[1] != "--workspace" || args[2] == "") {
			return errors.New(usage)
		}
	case "serve":
		if len(args) != 1 {
			return errors.New(usage)
		}
	case "migrate":
		if len(args) != 2 || (args[1] != "up" && args[1] != "status") {
			return errors.New(usage)
		}
	default:
		return errors.New(usage)
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	var store *indexstore.Store
	if cfg.MySQL.DSN != "" {
		store, err = indexstore.Open(cfg.MySQL.DSN)
		if err != nil {
			return err
		}
		defer store.Close()
	}
	if args[0] == "serve" {
		return serve(ctx, cfg.Server.Port, store, log)
	}
	if store == nil {
		return errors.New("MySQL DSN required; set DEVKNOWLEDGE_MYSQL_DSN or configure mysql.dsn")
	}
	if args[0] == "reindex" {
		data, err := openAppData()
		if err != nil {
			return err
		}
		defer data.Close()
		id := ""
		if len(args) == 3 {
			id = args[2]
		}
		log.Info("reindex.start")
		result, err := workspaceRuntime(data, store).Reindex(ctx, id)
		if result == nil {
			result = []service.ReindexResult{}
		}
		if encodeErr := json.NewEncoder(out).Encode(result); encodeErr != nil {
			return encodeErr
		}
		if err != nil {
			var denied *service.WriteRejection
			if errors.As(err, &denied) {
				return denied
			}
			if errors.Is(err, service.ErrUnknownWorkspace) {
				return errors.New("E_WORKSPACE_UNKNOWN: workspace is not registered")
			}
			return errors.New("reindex did not complete for every selected workspace; inspect the reconciliation result")
		}
		return nil
	}
	if args[1] == "up" {
		data, err := openAppData()
		if err != nil {
			return err
		}
		defer data.Close()
		if err := store.MigrateUp(ctx); err != nil {
			return err
		}
	}
	return migrationStatus(ctx, store, out)
}

func workspaceRuntime(data *appdata.Store, store *indexstore.Store) *service.Workspaces {
	workspaces := service.NewWorkspaces(data, store.Health)
	if store == nil {
		return workspaces
	}
	workspaces = service.NewIndexedWorkspaces(workspaces, store, workspacePathProbe)
	workspaces = service.WithWorkspaceProfileProbe(workspaces, workspaceProfileProbe)
	workspaces = service.NewEditorWorkspaces(workspaces, store)
	return service.NewDerivedWorkspaces(workspaces, store)
}

func openAppData() (*appdata.Store, error) {
	path, err := appdata.Path()
	if err != nil {
		return nil, errors.New("invalid application data path; check DEVKNOWLEDGE_APP_DATA")
	}
	return appdata.Open(path)
}

func migrationStatus(ctx context.Context, store *indexstore.Store, out io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state, err := store.Schema(ctx)
	if err != nil {
		return err
	}
	status := struct {
		Expected int    `json:"expected_version"`
		Applied  *int64 `json:"applied_version"`
		Dirty    bool   `json:"dirty"`
	}{Expected: migrations.LatestVersion, Dirty: state.Dirty}
	if state.Applied {
		status.Applied = &state.Version
	}
	return json.NewEncoder(out).Encode(status)
}

func serve(ctx context.Context, port int, store *indexstore.Store, log *slog.Logger) error {
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("could not bind local HTTP port %d; check whether it is in use", port)
	}
	defer listener.Close()
	data, err := openAppData()
	if err != nil {
		return err
	}
	defer data.Close()

	gin.SetMode(gin.ReleaseMode)
	port = listener.Addr().(*net.TCPAddr).Port
	workspaces := workspaceRuntime(data, store)
	server := &http.Server{
		Handler:           httpapi.NewWithWorkspaces(port, store.Health, web.Dist, workspaces),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    32 << 10,
	}
	health := store.Health(ctx)
	log.Info("local HTTP server ready", "port", port, "status", health.Status,
		"db", health.DB, "schema", health.Schema, "reasons", health.Reasons)
	if store != nil {
		replayCtx, cancelReplay := context.WithCancel(ctx)
		replayDone := make(chan struct{})
		reconcileDone := make(chan struct{})
		defer func() { cancelReplay(); <-replayDone; <-reconcileDone }()
		initialReplay := make(chan struct{})
		go func() {
			defer close(replayDone)
			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			_ = workspaces.ReplaySaves(replayCtx)
			close(initialReplay)
			for {
				select {
				case <-replayCtx.Done():
					return
				case <-ticker.C:
					_ = workspaces.ReplaySaves(replayCtx)
				}
			}
		}()
		go func() {
			defer close(reconcileDone)
			<-initialReplay
			workspaces.RunReconciliation(replayCtx, 30*time.Second, 350*time.Millisecond)
		}()
	}

	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if server.Shutdown(deadline) != nil {
				server.Close()
			}
		case <-stopped:
		}
	}()
	defer close(stopped)
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errors.New("local HTTP server stopped unexpectedly")
	}
	return nil
}
