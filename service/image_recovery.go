package service

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/shirou/gopsutil/disk"
)

var imageRecoveryStore atomic.Pointer[StudioTaskStore]

// SetImageRecoveryStore is called during startup, before serving requests.
func SetImageRecoveryStore(store *StudioTaskStore) { imageRecoveryStore.Store(store) }

// ImageRecovery captures a synchronous response even when its client has left.
// It never stores credentials or replays the original generation request.
type ImageRecovery struct {
	store    *StudioTaskStore
	entry    *studioTaskEntry
	file     *os.File
	size     int64
	err      error
	finished bool
}

func BeginImageRecovery(info *relaycommon.RelayInfo, request *dto.ImageRequest) (*ImageRecovery, error) {
	if info.IsPlayground || info.IsChannelTest || info.IsStream || info.UserId <= 0 || info.TokenId <= 0 {
		return nil, nil
	}
	path, _, _ := strings.Cut(info.RequestURLPath, "?")
	if !slices.Contains([]string{"/v1/images/generations", "/v1/images/edits", "/v1/edits"}, path) {
		return nil, nil
	}
	store := imageRecoveryStore.Load()
	if store == nil {
		return nil, errors.New("image result storage is unavailable")
	}
	if !studioTaskID.MatchString(info.RequestId) {
		return nil, errors.New("invalid image request ID")
	}
	quality, format, background := request.Quality, "auto", "auto"
	_ = common.Unmarshal(request.OutputFormat, &format)
	_ = common.Unmarshal(request.Background, &background)
	if !slices.Contains([]string{"auto", "low", "medium", "high", "standard", "hd"}, quality) {
		quality = "auto"
	}
	if !slices.Contains([]string{"auto", "png", "jpeg", "webp", "gif", "svg"}, format) {
		format = "auto"
	}
	if !slices.Contains([]string{"auto", "opaque", "transparent"}, background) {
		background = "auto"
	}
	size := request.Size
	if size == "" {
		size = "auto"
	}
	metadata, err := common.Marshal(map[string]any{
		"source": "api", "styleId": nil, "referenceCount": 0,
		"parameters": map[string]any{"prompt": request.Prompt, "model": info.OriginModelName,
			"group": info.UsingGroup, "size": size, "quality": quality, "format": format,
			"background": background, "count": info.RequestedImageCount()},
	})
	if err != nil {
		return nil, err
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if _, exists := store.entries[info.RequestId]; exists {
		return nil, errors.New("image request ID already exists")
	}
	active := 0
	for _, entry := range store.entries {
		if entry.busy || entry.Task.Status == "queued" || entry.Task.Status == "downloading" {
			active++
		}
	}
	if active >= 128 {
		return nil, errors.New("image task queue is full")
	}
	usage, err := disk.Usage(store.root)
	if err != nil {
		return nil, err
	}
	reserve := uint64(active+1)*uint64(studioMaxResponseBytes+4*studioMaxImageBytes+ImageStudioMaxBody) + (512 << 20)
	if usage.Free < reserve {
		return nil, errors.New("image task storage is full")
	}
	now := time.Now()
	entry := &studioTaskEntry{busy: true,
		Request: StudioTaskRequest{OwnerID: info.UserId, TokenID: info.TokenId, APIResult: true, Model: info.OriginModelName, Group: info.UsingGroup},
		Task:    StudioTask{ID: info.RequestId, Status: "generating", CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(ImageStudioRetention).Unix(), Metadata: metadata, Images: []StudioTaskImage{}},
	}
	dir := filepath.Join(store.root, info.RequestId)
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(dir, "response.tmp"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		err = store.save(entry)
	}
	if err != nil {
		if file != nil {
			_ = file.Close()
		}
		_ = os.RemoveAll(dir)
		return nil, err
	}
	store.entries[info.RequestId] = entry
	return &ImageRecovery{store: store, entry: entry, file: file}, nil
}

func (r *ImageRecovery) Write(p []byte) {
	if r == nil || r.err != nil {
		return
	}
	if r.size+int64(len(p)) > studioMaxResponseBytes {
		r.err = errors.New("image response exceeds storage limit")
		return
	}
	var n int
	n, r.err = r.file.Write(p)
	r.size += int64(n)
	if r.err == nil && n != len(p) {
		r.err = io.ErrShortWrite
	}
}

func (r *ImageRecovery) ExpiresAt() int64 { return r.entry.Task.ExpiresAt }

func (r *ImageRecovery) Deliver(writer io.Writer) error {
	file, err := os.Open(filepath.Join(r.store.root, r.entry.Task.ID, "response.json"))
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = io.Copy(writer, file)
	return err
}

// Commit archives the response and original images before settlement, reusing
// the studio downloader without submitting another generation.
func (r *ImageRecovery) Commit(ctx context.Context, contentType string) error {
	if r == nil {
		return nil
	}
	if r.err != nil {
		return r.err
	}
	if r.size == 0 {
		return errors.New("empty image result")
	}
	if err := r.file.Sync(); err != nil {
		return err
	}
	if err := r.file.Close(); err != nil {
		return err
	}
	dir := filepath.Join(r.store.root, r.entry.Task.ID)
	if err := os.Rename(filepath.Join(dir, "response.tmp"), filepath.Join(dir, "response.json")); err != nil {
		return err
	}
	r.store.mu.Lock()
	r.entry.Task.Status = "downloading"
	r.entry.Request.ResponseContentType = "application/json"
	if strings.HasPrefix(contentType, "text/event-stream") {
		r.entry.Request.ResponseContentType = "text/event-stream"
	}
	if err := r.store.save(r.entry); err != nil {
		r.store.mu.Unlock()
		return err
	}
	// The durable response survives a crash; keep the entry busy while originals
	// are archived. Billing must not succeed with only an expiring upstream URL.
	r.finished = true
	r.store.mu.Unlock()
	err := r.store.process(ctx, r.entry, false)
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	r.entry.busy = false
	if err != nil {
		r.entry.Task.Status = "download_failed"
		r.entry.Task.Error = "Could not download the generated image. Retry the download without generating again."
	} else {
		r.entry.Task.Status = "ready"
	}
	if saveErr := r.store.save(r.entry); saveErr != nil {
		return saveErr
	}
	return err
}

func (r *ImageRecovery) Abort() {
	if r == nil || r.finished {
		return
	}
	_ = r.file.Close()
	r.store.mu.Lock()
	defer r.store.mu.Unlock()
	delete(r.store.entries, r.entry.Task.ID)
	_ = os.RemoveAll(filepath.Join(r.store.root, r.entry.Task.ID))
	r.finished = true
}

// API lookups require the original key as well as the owner. Dashboard access
// continues to use the studio's account ownership check.
func (s *StudioTaskStore) GetAPIResult(owner, token int, id string) (StudioTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok || !e.Request.APIResult || owner <= 0 || token <= 0 || e.Request.OwnerID != owner || e.Request.TokenID != token || time.Now().Unix() >= e.Task.ExpiresAt {
		return StudioTask{}, ErrStudioTaskNotFound
	}
	return cloneStudioTask(e.Task), nil
}

func (s *StudioTaskStore) ListAPIResults(owner, token int) []StudioTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []StudioTask{}
	for _, entry := range s.entries {
		if owner > 0 && token > 0 && entry.Request.APIResult && entry.Request.OwnerID == owner && entry.Request.TokenID == token && time.Now().Unix() < entry.Task.ExpiresAt {
			result = append(result, cloneStudioTask(entry.Task))
		}
	}
	slices.SortFunc(result, func(a, b StudioTask) int { return cmp.Compare(b.CreatedAt, a.CreatedAt) })
	return result[:min(30, len(result))]
}

func (s *StudioTaskStore) APIResultResponse(owner, token int, id string) (*os.File, string, error) {
	// Keep the lock through opening so expiration/deletion cannot swap the file.
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok || !e.Request.APIResult || owner <= 0 || token <= 0 || e.Request.OwnerID != owner || e.Request.TokenID != token || time.Now().Unix() >= e.Task.ExpiresAt || e.Task.Status == "generating" {
		return nil, "", ErrStudioTaskNotFound
	}
	file, err := os.Open(filepath.Join(s.root, id, "response.json"))
	return file, e.Request.ResponseContentType, err
}

// Use the same payload rule as image settlement: object data is one image;
// split url/b64 entries represent the larger payload-bearing set, not their sum.
type recoveredImagePayload struct {
	URL    string `json:"url"`
	Base64 string `json:"b64_json"`
}

func decodeRecoveredImagePayloads(reader io.Reader, contentType string) ([]recoveredImagePayload, error) {
	var items []recoveredImagePayload
	if strings.HasPrefix(contentType, "text/event-stream") {
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 64<<10), int(studioMaxResponseBytes))
		for scanner.Scan() {
			data, ok := strings.CutPrefix(scanner.Text(), "data:")
			if !ok {
				continue
			}
			var event struct {
				Type string `json:"type"`
				recoveredImagePayload
			}
			if common.UnmarshalJsonStr(strings.TrimSpace(data), &event) == nil && (event.Type == "image_generation.completed" || event.Type == "image_edit.completed") {
				items = append(items, event.recoveredImagePayload)
				if len(items) > ImageStudioMaxResults {
					return nil, errors.New("too many recovered images")
				}
			}
		}
		if err := scanner.Err(); err != nil {
			return nil, err
		}
	} else {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := common.DecodeJson(reader, &envelope); err != nil {
			return nil, err
		}
		if common.GetJsonType(envelope.Data) == "object" {
			var item recoveredImagePayload
			if err := common.Unmarshal(envelope.Data, &item); err != nil {
				return nil, err
			}
			items = []recoveredImagePayload{item}
		} else if err := common.Unmarshal(envelope.Data, &items); err != nil {
			return nil, err
		}
	}
	urls, b64s := make([]recoveredImagePayload, 0), make([]recoveredImagePayload, 0)
	for _, item := range items {
		if item.URL != "" {
			urls = append(urls, item)
		}
		if item.Base64 != "" {
			b64s = append(b64s, item)
		}
	}
	if len(b64s) >= len(urls) {
		return b64s, nil
	}
	return urls, nil
}
