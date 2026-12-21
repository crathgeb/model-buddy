package ui

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/crathgeb/model-buddy/internal/update"
)

const installBudget = 3 * time.Minute

type updateState struct {
	version    string
	commit     string
	buildDate  string
	executable string
	source     update.Source
	restart    func(exe string, unlock func() error)
	busy       atomic.Bool

	// Detects a newer binary installed underneath this running server.
	installedMu      sync.Mutex
	installedStamp   fileStamp
	installedVersion string
}

type fileStamp struct {
	size    int64
	modTime time.Time
}

func stampFile(path string) (fileStamp, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return fileStamp{}, false
	}
	return fileStamp{size: info.Size(), modTime: info.ModTime()}, true
}

// installedBinaryVersion returns the version of the binary now on disk. It runs
// that binary only when the file has changed since the last look.
func (s *Server) installedBinaryVersion(ctx context.Context) string {
	s.upd.installedMu.Lock()
	defer s.upd.installedMu.Unlock()
	stamp, ok := stampFile(s.upd.executable)
	if !ok || stamp == s.upd.installedStamp {
		return s.upd.installedVersion
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	v, err := update.RunBinaryVersion(ctx, s.upd.executable)
	if err != nil {
		return s.upd.installedVersion
	}
	s.upd.installedStamp, s.upd.installedVersion = stamp, v
	return v
}

func (s *Server) initUpdate(opts Options) {
	v := strings.TrimSpace(opts.Version)
	if v == "" {
		v = "dev"
	}
	src := opts.ReleaseSource
	if src == nil {
		src = update.NewReleaseSource()
	}
	exe := opts.Executable
	if exe == "" {
		exe, _ = os.Executable()
	}
	s.upd.version = v
	s.upd.commit = opts.Commit
	s.upd.buildDate = opts.BuildDate
	s.upd.executable = exe
	s.upd.source = src
	s.upd.restart = opts.Restart
	// At startup the binary on disk is the one now running.
	s.upd.installedVersion = v
	s.upd.installedStamp, _ = stampFile(exe)
}

// VersionResponse is returned by GET /api/version.
type VersionResponse struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	// InstalledVersion is the version of the binary on disk. RestartRequired is
	// true when it is newer than this running server.
	InstalledVersion string `json:"installed_version"`
	RestartRequired  bool   `json:"restart_required"`
}

// UpdateRequest is the body of POST /api/update.
type UpdateRequest struct {
	Version string `json:"version"`
}

// UpdateResponse is returned by POST /api/update (200 and 202).
type UpdateResponse struct {
	Status  string `json:"status"` // "up_to_date" | "restarting" | "installed"
	Version string `json:"version"`
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	installed := s.installedBinaryVersion(r.Context())
	writeJSON(w, http.StatusOK, VersionResponse{
		Version:          s.upd.version,
		Commit:           s.upd.commit,
		BuildDate:        s.upd.buildDate,
		InstalledVersion: installed,
		RestartRequired:  update.VersionBefore(s.upd.version, installed),
	})
}

func (s *Server) handleGetUpdate(w http.ResponseWriter, r *http.Request) {
	refresh := r.URL.Query().Get("refresh")
	force := refresh == "1" || refresh == "true"
	checker := &update.Checker{
		Source:    s.upd.source,
		CachePath: s.paths.UpdateCheckFile(),
		Current:   s.upd.version,
		Now:       s.nowFn,
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := checker.Check(ctx, force)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "update check failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// isLoopbackPeer reports whether the TCP peer of r is a loopback address.
func isLoopbackPeer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func decodeUpdateRequest(r *http.Request) (UpdateRequest, error) {
	var req UpdateRequest
	if r.Body == nil {
		return req, errors.New("request body is empty")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return req, errors.New("invalid json body: " + err.Error())
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return req, errors.New("invalid json body: unexpected trailing data")
	}
	return req, nil
}

func (s *Server) handlePostUpdate(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackPeer(r) {
		writeJSONError(w, http.StatusForbidden, "updates may only be triggered from a loopback connection")
		return
	}
	req, err := decodeUpdateRequest(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	target := update.NormalizeVersion(req.Version)
	if target == "" {
		writeJSONError(w, http.StatusBadRequest, "version must be MAJOR.MINOR.PATCH")
		return
	}
	current := s.upd.version
	if cur := update.NormalizeVersion(current); cur == target {
		writeJSON(w, http.StatusOK, UpdateResponse{Status: "up_to_date", Version: target})
		return
	}
	if update.VersionBefore(target, current) {
		writeJSONError(w, http.StatusConflict, "refusing to downgrade from "+current+" to "+target)
		return
	}
	if !s.upd.busy.CompareAndSwap(false, true) {
		writeJSONError(w, http.StatusConflict, "an update is already in progress")
		return
	}
	released := false
	defer func() {
		if !released {
			s.upd.busy.Store(false)
		}
	}()

	ctx, cancel := context.WithTimeout(r.Context(), installBudget)
	defer cancel()
	res, err := update.Install(ctx, update.InstallOptions{
		Executable: s.upd.executable,
		Target:     target,
		Source:     s.upd.source,
		KeepLock:   true,
	})
	if err != nil {
		switch {
		case errors.Is(err, update.ErrWouldDowngrade):
			writeJSONError(w, http.StatusConflict, err.Error())
		case errors.Is(err, update.ErrReleaseUnavailable):
			writeJSONError(w, http.StatusBadGateway, err.Error())
		case errors.Is(err, context.DeadlineExceeded):
			writeJSONError(w, http.StatusConflict, "another update holds the install lock: "+err.Error())
		default:
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	// A no-op install (another process already put the target on disk) still
	// needs a restart: the running process is on an older version.

	if s.upd.restart == nil {
		_ = res.Unlock()
		writeJSON(w, http.StatusOK, UpdateResponse{Status: "installed", Version: target})
		return
	}

	writeJSON(w, http.StatusAccepted, UpdateResponse{Status: "restarting", Version: target})
	_ = http.NewResponseController(w).Flush()
	// The restart owner keeps the install lock until exec (or failure); the
	// busy flag stays set so no second install starts in this process.
	released = true
	s.upd.restart(res.Path, res.Unlock)
}
