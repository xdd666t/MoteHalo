package desktopipc

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"motehalo/backend/internal/core/i18n"
)

const (
	maxRegisteredLocalFiles = 512
	maxStageUploadBytes     = 512 * 1024 * 1024 // 512 MB per staged file
)

// LocalFileMeta 描述后端签发的受控本地文件句柄（供跨功能流式读取与外部扩展接力共享）。
type LocalFileMeta struct {
	Token     string `json:"token"`
	Path      string `json:"path"`
	Name      string `json:"name"`
	Ext       string `json:"ext"`
	SizeBytes int64  `json:"sizeBytes"`
	MimeType  string `json:"mimeType"`
	StreamURL string `json:"streamUrl"`
	AddedAt   int64  `json:"addedAt"`
}

type localFileEntry struct {
	token string
	path  string
}

// LocalFileRegistry 维护不透明 256-bit 随机令牌与本地白名单路径的有界映射，严禁按原始路径参数任意读取文件。
type LocalFileRegistry struct {
	mu       sync.RWMutex
	byToken  map[string]string
	byPath   map[string]string
	order    []localFileEntry
	stageDir string
}

func NewLocalFileRegistry(stageDir string) *LocalFileRegistry {
	return &LocalFileRegistry{
		byToken:  make(map[string]string),
		byPath:   make(map[string]string),
		order:    make([]localFileEntry, 0, 64),
		stageDir: strings.TrimSpace(stageDir),
	}
}

func (r *LocalFileRegistry) RegisterPath(absPath string, baseURL string) (LocalFileMeta, error) {
	cleaned := filepath.Clean(strings.TrimSpace(absPath))
	if cleaned == "" || cleaned == "." {
		return LocalFileMeta{}, fmt.Errorf("%s", i18n.T("desktopipc.stream.emptyPath"))
	}
	abs, err := filepath.Abs(cleaned)
	if err != nil {
		return LocalFileMeta{}, fmt.Errorf(i18n.T("desktopipc.stream.resolvePathFailed"), err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return LocalFileMeta{}, fmt.Errorf(i18n.T("desktopipc.stream.fileNotFound"), abs)
	}
	if info.IsDir() {
		return LocalFileMeta{}, fmt.Errorf(i18n.T("desktopipc.stream.pathIsDir"), abs)
	}

	normKey := strings.ToLower(filepath.ToSlash(abs))
	r.mu.Lock()
	token, exists := r.byPath[normKey]
	if !exists {
		token = randomFileToken()
		r.byToken[token] = abs
		r.byPath[normKey] = token
		r.order = append(r.order, localFileEntry{token: token, path: normKey})
		if len(r.order) > maxRegisteredLocalFiles {
			evict := r.order[0]
			r.order = r.order[1:]
			delete(r.byToken, evict.token)
			delete(r.byPath, evict.path)
		}
	}
	r.mu.Unlock()

	return buildLocalFileMeta(token, abs, info.Size(), baseURL), nil
}

func (r *LocalFileRegistry) Resolve(token string) (string, bool) {
	cleanToken := strings.TrimSpace(token)
	if cleanToken == "" {
		return "", false
	}
	r.mu.RLock()
	p, ok := r.byToken[cleanToken]
	r.mu.RUnlock()
	return p, ok
}

func (s *Server) RegisterLocalFile(absPath string) (LocalFileMeta, error) {
	return s.fileRegistry.RegisterPath(absPath, s.BaseURL())
}

func (s *Server) RegisterLocalFiles(paths []string) []LocalFileMeta {
	out := make([]LocalFileMeta, 0, len(paths))
	for _, p := range paths {
		if meta, err := s.RegisterLocalFile(p); err == nil {
			out = append(out, meta)
		}
	}
	return out
}

func (s *Server) handleLocalFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/api/local-file/")
	if idx := strings.IndexByte(token, '/'); idx >= 0 {
		token = token[:idx]
	}
	absPath, ok := s.fileRegistry.Resolve(token)
	if !ok {
		http.Error(w, "file token not found", http.StatusNotFound)
		return
	}
	f, err := os.Open(absPath)
	if err != nil {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.Error(w, "file unavailable", http.StatusNotFound)
		return
	}

	mimeType := detectLocalMime(absPath)
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("Accept-Ranges", "bytes")
	http.ServeContent(w, r, filepath.Base(absPath), info.ModTime(), f)
}

func (s *Server) handleStageFile(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !s.checkAuth(r) {
		writeStageJSONError(w, http.StatusUnauthorized, i18n.T("desktopipc.stream.authFailed"))
		return
	}
	stageDir := s.fileRegistry.stageDir
	if stageDir == "" {
		stageDir = filepath.Join(os.TempDir(), "motehalo-staged")
	}
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		writeStageJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var src io.Reader
	var fileName string
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeStageJSONError(w, http.StatusBadRequest, i18n.T("desktopipc.stream.parseFormFailed")+err.Error())
			return
		}
		mf, hdr, err := r.FormFile("file")
		if err != nil {
			writeStageJSONError(w, http.StatusBadRequest, i18n.T("desktopipc.stream.missingFileField")+err.Error())
			return
		}
		defer mf.Close()
		src = mf
		fileName = hdr.Filename
	} else {
		src = r.Body
		fileName = r.URL.Query().Get("name")
		if fileName == "" {
			fileName = r.Header.Get("X-File-Name")
		}
	}

	safeName := sanitizeStagedName(fileName)
	diskName := safeName
	if len(diskName) > 240 {
		ext := filepath.Ext(diskName)
		if len(ext) > 32 {
			ext = ""
		}
		diskName = "staged-file" + ext
	}
	destPath := filepath.Join(stageDir, fmt.Sprintf("%s-%s", randomFileToken()[:10], diskName))
	tmpFile, err := os.CreateTemp(stageDir, ".motehalo-stage-*.tmp")
	if err != nil {
		writeStageJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	written, copyErr := io.Copy(tmpFile, io.LimitReader(src, maxStageUploadBytes+1))
	syncErr := tmpFile.Sync()
	closeErr := tmpFile.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		writeStageJSONError(w, http.StatusInternalServerError, i18n.T("desktopipc.stream.writeStagedFailed"))
		return
	}
	if written > maxStageUploadBytes {
		writeStageJSONError(w, http.StatusRequestEntityTooLarge, i18n.T("desktopipc.stream.stageSizeLimit"))
		return
	}
	if err = os.Rename(tmpPath, destPath); err != nil {
		writeStageJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cleanup = false

	meta, err := s.RegisterLocalFile(destPath)
	if err != nil {
		writeStageJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	meta.Name = safeName
	meta.Ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(safeName), "."))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "file": meta})
}

func writeStageJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
}

func buildLocalFileMeta(token, absPath string, sizeBytes int64, baseURL string) LocalFileMeta {
	name := filepath.Base(absPath)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	streamPath := "/api/local-file/" + token
	if strings.TrimSpace(baseURL) != "" {
		streamPath = strings.TrimRight(baseURL, "/") + streamPath
	}
	return LocalFileMeta{
		Token:     token,
		Path:      absPath,
		Name:      name,
		Ext:       ext,
		SizeBytes: sizeBytes,
		MimeType:  detectLocalMime(absPath),
		StreamURL: streamPath,
		AddedAt:   time.Now().UnixMilli(),
	}
}

func detectLocalMime(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".ogg":
		return "audio/ogg"
	case ".pdf":
		return "application/pdf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".gif":
		return "image/gif"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	}
	if guessed := mime.TypeByExtension(ext); guessed != "" {
		return guessed
	}
	return "application/octet-stream"
}

func sanitizeStagedName(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" || base == `\` {
		return "dropped-file.bin"
	}
	cleaned := strings.Map(func(r rune) rune {
		if r < 32 || r == '<' || r == '>' || r == ':' || r == '"' || r == '/' || r == '\\' || r == '|' || r == '?' || r == '*' {
			return '_'
		}
		return r
	}, base)
	cleaned = strings.TrimRight(cleaned, " .")
	if cleaned == "" {
		return "dropped-file.bin"
	}
	return cleaned
}

func randomFileToken() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
