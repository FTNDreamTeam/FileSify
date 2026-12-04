package storage

import (
	"context"
	"io"

	"github.com/minio/minio-go/v7"
)

type ObjectStore interface {
	//Put uploads an object to the specified bucket with the given name and content.
	Put(ctx context.Context, bucket, object string, r io.Reader, size int64, contentType string) error

	//Get retrieves an object from the specified bucket with the given name.
	Get(ctx context.Context, bucket, object string) (io.ReadCloser, error)

	//Delete removes an object from the specified bucket with the given name.
	Delete(ctx context.Context, bucket, object string) error

	//CreateBucket creates a new bucket with the given name.
	CreateBucket(ctx context.Context, bucket string) error

	//ListObjects lists the objects in the specified bucket with the given options.
	ListObjects(ctx context.Context, bucket string, opts minio.ListObjectsOptions) <-chan minio.ObjectInfo

	//CopyObject copies an object from the source bucket and object name to the destination bucket and object name.
	CopyObject(ctx context.Context, destBucket, destObject, srcBucket, srcObject string) error

	//Stat returns the metadata of an object in the specified bucket with the given name, without downloading its body.
	Stat(ctx context.Context, bucket, object string) (minio.ObjectInfo, error)
}
