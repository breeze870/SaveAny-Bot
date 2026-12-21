package api

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/tg"
	"github.com/krau/SaveAny-Bot/client/bot"
	userclient "github.com/krau/SaveAny-Bot/client/user"
	"github.com/krau/SaveAny-Bot/common/utils/tgutil"
	"github.com/krau/SaveAny-Bot/database"
	"github.com/krau/SaveAny-Bot/pkg/enums/tasktype"
	"github.com/krau/mygotg/ext"
	tgstorage "github.com/krau/mygotg/storage"
	"golang.org/x/time/rate"
)

const (
	thumbnailMaxSize   = 128 << 10
	thumbnailMaxEdge   = 512
	thumbnailCacheSize = 64
	thumbnailCacheTTL  = 2 * time.Minute
	thumbnailTimeout   = 4 * time.Second
)

type thumbnailSource struct {
	chatID    int64
	messageID int
}

type thumbnailKey struct {
	taskID string
	index  int
	thumbnailSource
}

type thumbnailImage struct {
	body []byte
	mime string
}

type thumbnailCacheEntry struct {
	thumbnailImage
	expires time.Time
}

type taskThumbnailService struct {
	mu      sync.Mutex
	cache   map[thumbnailKey]thumbnailCacheEntry
	slots   chan struct{}
	pending chan struct{}
	limiter *rate.Limiter
	fetch   func(context.Context, thumbnailSource) thumbnailImage
}

func newTaskThumbnailService(fetch func(context.Context, thumbnailSource) thumbnailImage) *taskThumbnailService {
	return &taskThumbnailService{
		cache: make(map[thumbnailKey]thumbnailCacheEntry), slots: make(chan struct{}, 4), pending: make(chan struct{}, 12),
		limiter: rate.NewLimiter(2, 6), fetch: fetch,
	}
}

func (s *taskThumbnailService) cached(key thumbnailKey) (thumbnailImage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if ok && time.Now().Before(entry.expires) {
		return entry.thumbnailImage, true
	}
	delete(s.cache, key)
	return thumbnailImage{}, false
}

func (s *taskThumbnailService) remember(key thumbnailKey, img thumbnailImage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	// Negative results remain briefly cached to avoid hammering Telegram
	// for old or inaccessible messages; never persist this cache on disk.
	ttl := thumbnailCacheTTL
	if len(img.body) == 0 {
		ttl = 15 * time.Second
	}
	for candidate, entry := range s.cache {
		if !now.Before(entry.expires) {
			delete(s.cache, candidate)
		}
	}
	if len(s.cache) >= thumbnailCacheSize {
		for oldest := range s.cache {
			delete(s.cache, oldest)
			break
		}
	}
	s.cache[key] = thumbnailCacheEntry{thumbnailImage: img, expires: now.Add(ttl)}
}

func (s *server) getTaskThumbnail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if sessionFromContext(r.Context()) == nil {
		WriteError(w, http.StatusForbidden, "web_session_required", "web session required")
		return
	}
	// This GET endpoint initiates an authenticated Telegram read; cross-site
	// image embeds cannot trigger it, even with a cross-site-capable cookie.
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
		http.NotFound(w, r)
		return
	}
	index, err := strconv.Atoi(r.PathValue("index"))
	id := r.PathValue("id")
	if err != nil || index < 1 || index > 100_000 || id == "" || len(id) > 64 {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), thumbnailTimeout)
	defer cancel()
	source, ok := storedThumbnailSource(ctx, id, index)
	if !ok {
		http.NotFound(w, r)
		return
	}
	service := s.thumbnails
	key := thumbnailKey{id, index, source}
	img, hit := service.cached(key)
	if !hit {
		select {
		case service.pending <- struct{}{}:
			defer func() { <-service.pending }()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		select {
		case service.slots <- struct{}{}:
			defer func() { <-service.slots }()
		case <-ctx.Done():
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if service.limiter.Wait(ctx) != nil {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		// Another viewport can request the same image while this request is
		// waiting for a slot.
		if img, hit = service.cached(key); !hit {
			img = service.fetch(ctx, source)
			if ctx.Err() == nil {
				service.remember(key, img)
			}
		}
	}
	if len(img.body) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", img.mime)
	w.Header().Set("Content-Length", strconv.Itoa(len(img.body)))
	_, _ = w.Write(img.body)
}

func storedThumbnailSource(ctx context.Context, id string, index int) (thumbnailSource, bool) {
	record, err := database.GetTaskRecord(ctx, id)
	if err != nil || record.Type != tasktype.TaskTypeTgfiles.String() {
		return thumbnailSource{}, false
	}
	if spec, ok := telegramFileSpec(record); ok {
		if index > len(spec.Items) {
			return thumbnailSource{}, false
		}
		item := spec.Items[index-1]
		if item.ChatID != 0 && item.MessageID > 0 && isVideoFilename(item.Name) {
			return thumbnailSource{item.ChatID, item.MessageID}, true
		}
		return thumbnailSource{}, false
	}
	items, err := database.ListTaskItems(ctx, id)
	if err != nil {
		return thumbnailSource{}, false
	}
	for _, item := range items {
		if item.Index == index && item.SourceChatID != 0 && item.SourceMsgID > 0 && isVideoFilename(item.Name) {
			return thumbnailSource{item.SourceChatID, item.SourceMsgID}, true
		}
	}
	return thumbnailSource{}, false
}

func isVideoFilename(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".mp4", ".m4v", ".mkv", ".mov", ".webm", ".avi", ".mpeg", ".mpg", ".flv", ".wmv", ".3gp", ".ts", ".m2ts":
		return true
	default:
		return false
	}
}

func fetchTaskThumbnail(ctx context.Context, source thumbnailSource) thumbnailImage {
	return fetchTaskThumbnailWithClients(ctx, source, []*ext.Context{bot.ExtContext(), userclient.GetCtx()})
}

func fetchTaskThumbnailWithClients(ctx context.Context, source thumbnailSource, clients []*ext.Context) thumbnailImage {
	for _, client := range clients {
		if client == nil || client.Context.Err() != nil || ctx.Err() != nil {
			continue
		}
		msgs := getThumbnailSourceMessages(ctx, client, source)
		for _, item := range msgs {
			msg, ok := item.(*tg.Message)
			// A non-channel messages.getMessages lookup is scoped to the
			// session rather than the requested peer; verify both IDs.
			if !ok || msg.ID != source.messageID || tgutil.ChatIdFromPeer(msg.PeerID) != source.chatID {
				continue
			}
			if img := documentVideoThumbnail(ctx, msg.Media, client.Raw); len(img.body) != 0 {
				return img
			}
		}
	}
	return thumbnailImage{}
}

func getThumbnailSourceMessages(ctx context.Context, client *ext.Context, source thumbnailSource) []tg.MessageClass {
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: source.messageID}}
	marked := constant.TDLibPeerID(source.chatID)
	var result tg.MessagesMessagesClass
	var err error
	switch {
	case marked.IsChannel():
		plain := marked.ToPlain()
		peer := client.PeerStorage.GetPeerByIdAndType(plain, tgstorage.TypeChannel)
		if peer.ID == 0 {
			peer = client.PeerStorage.GetPeerByIdAndType(source.chatID, tgstorage.TypeChannel)
		}
		if peer.ID == 0 {
			return nil
		}
		result, err = client.Raw.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: plain, AccessHash: peer.AccessHash},
			ID:      ids,
		})
	case marked.IsUser(), marked.IsChat():
		result, err = client.Raw.MessagesGetMessages(ctx, ids)
	default:
		return nil
	}
	if err != nil || result == nil {
		return nil
	}
	if messages, ok := result.AsModified(); ok {
		return messages.GetMessages()
	}
	return nil
}

type thumbnailRPC interface {
	UploadGetFile(context.Context, *tg.UploadGetFileRequest) (tg.UploadFileClass, error)
}

func documentVideoThumbnail(ctx context.Context, media tg.MessageMediaClass, raw thumbnailRPC) thumbnailImage {
	msg, ok := media.(*tg.MessageMediaDocument)
	if !ok || msg.Document == nil {
		return thumbnailImage{}
	}
	doc, ok := msg.Document.AsNotEmpty()
	if !ok {
		return thumbnailImage{}
	}
	video := strings.HasPrefix(strings.ToLower(doc.MimeType), "video/")
	for _, attr := range doc.Attributes {
		if _, ok := attr.(*tg.DocumentAttributeVideo); ok {
			video = true
			break
		}
	}
	if !video {
		return thumbnailImage{}
	}
	var best *tg.PhotoSize
	for _, value := range doc.Thumbs {
		switch size := value.(type) {
		case *tg.PhotoCachedSize:
			if validThumbDimensions(size.W, size.H) {
				if img := validateThumbnail(size.Bytes); len(img.body) != 0 {
					return img
				}
			}
		case *tg.PhotoSize:
			if len(size.Type) == 1 && size.Type[0] >= 'a' && size.Type[0] <= 'z' &&
				size.Size > 0 && size.Size <= thumbnailMaxSize && validThumbDimensions(size.W, size.H) &&
				(best == nil || size.W*size.H > best.W*best.H) {
				best = size
			}
		}
	}
	if best == nil {
		return thumbnailImage{}
	}
	// A non-empty ThumbSize means Telegram reads its stored static image
	// rendition, never the video itself. Use at most one bounded request.
	result, err := raw.UploadGetFile(ctx, &tg.UploadGetFileRequest{
		Location: doc.AsInputDocumentFileLocation(best.Type),
		Limit:    thumbnailMaxSize,
	})
	if err != nil {
		return thumbnailImage{}
	}
	if file, ok := result.(*tg.UploadFile); ok && len(file.Bytes) == best.Size {
		return validateThumbnail(file.Bytes)
	}
	return thumbnailImage{}
}

func validThumbDimensions(w, h int) bool {
	return w > 0 && h > 0 && w <= thumbnailMaxEdge && h <= thumbnailMaxEdge
}

func validateThumbnail(data []byte) thumbnailImage {
	if len(data) == 0 || len(data) > thumbnailMaxSize {
		return thumbnailImage{}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !validThumbDimensions(cfg.Width, cfg.Height) {
		return thumbnailImage{}
	}
	var mime string
	switch format {
	case "jpeg":
		mime = "image/jpeg"
	case "png":
		mime = "image/png"
	default:
		return thumbnailImage{}
	}
	return thumbnailImage{body: append([]byte(nil), data...), mime: mime}
}
