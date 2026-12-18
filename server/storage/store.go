package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrObjectNotFound is returned when the requested object does not exist in the store.
var ErrObjectNotFound = errors.New("object not found")

// ObjectStore abstracts the blob storage used in cloud mode.
type ObjectStore interface {
	// PresignPut returns a URL the client can PUT the object body to.
	PresignPut(ctx context.Context, key string, ttl time.Duration) (string, error)
	// PresignGet returns a URL the client can GET the object from, served with an attachment name.
	PresignGet(ctx context.Context, key, downloadName string, ttl time.Duration) (string, error)
	// Head returns the stored size of an object, or ErrObjectNotFound.
	Head(ctx context.Context, key string) (int64, error)
	// Get opens an object for reading. The caller must close the returned reader.
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes a single object. Deleting a missing object is not an error.
	Delete(ctx context.Context, key string) error
	// DeletePrefix removes every object whose key starts with prefix.
	DeletePrefix(ctx context.Context, prefix string) error
}
