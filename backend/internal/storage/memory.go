package storage

import (
	"context"
	"sync"
	"time"
)

// Memory is a FileStorage that keeps objects in memory. It is for tests of
// code that depends on FileStorage; Put plays the part of the client that
// uploads to a presigned URL.
type Memory struct {
	mu      sync.Mutex
	objects map[string]memObject
	// Presigned records the options of the last PresignUpload per key.
	Uploads map[string]UploadOptions
}

type memObject struct {
	body        []byte
	contentType string
}

// NewMemory returns an empty store.
func NewMemory() *Memory {
	return &Memory{objects: map[string]memObject{}, Uploads: map[string]UploadOptions{}}
}

// Put stores an object, as a client would through an upload URL.
func (m *Memory) Put(key, contentType string, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = memObject{body: body, contentType: contentType}
}

// Has reports whether key exists.
func (m *Memory) Has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.objects[key]
	return ok
}

func (m *Memory) PresignUpload(_ context.Context, key string, o UploadOptions) (Presigned, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Uploads[key] = o
	return Presigned{
		URL: "https://storage.test/" + key + "?sig=upload", Method: "PUT",
		Headers:   map[string]string{"Content-Type": o.ContentType},
		ExpiresAt: time.Now().Add(UploadTTL),
	}, nil
}

func (m *Memory) PresignDownload(_ context.Context, key string, _ DownloadOptions) (Presigned, error) {
	return Presigned{URL: "https://storage.test/" + key + "?sig=download", Method: "GET", ExpiresAt: time.Now().Add(DownloadTTL)}, nil
}

func (m *Memory) Stat(_ context.Context, key string) (ObjectInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	if !ok {
		return ObjectInfo{}, ErrNotFound
	}
	return ObjectInfo{Size: int64(len(o.body)), ContentType: o.contentType}, nil
}

func (m *Memory) Head(_ context.Context, key string, n int) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	return o.body[:min(n, len(o.body))], nil
}

func (m *Memory) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *Memory) Read(_ context.Context, key string, max int64) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.objects[key]
	if !ok {
		return nil, ErrNotFound
	}
	if int64(len(o.body)) > max {
		return nil, ErrTooLarge
	}
	return append([]byte(nil), o.body...), nil
}
