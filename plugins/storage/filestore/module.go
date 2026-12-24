package filestore

import (
	"errors"

	"github.com/cocofhu/grasp/plugins/storage/filestore/s3"
	"github.com/cocofhu/grasp/plugins/storage/objectstore"
)

func New(bucket objectstore.Bucket) (*Store, error) {
	if bucket == nil {
		return nil, errors.New("payload bucket is required")
	}
	return &Store{backend: s3.New(bucket)}, nil
}
