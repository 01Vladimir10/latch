// Package syncer exchanges encrypted sync files between devices through any
// storage that can hold a few files. The storage is not trusted: it sees file
// names, sizes and times, and can at worst withhold updates.
package syncer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"latch/internal/vault"
)

// Store is a flat set of files. Each device only ever writes its own file, so
// no locking is needed. Read returns fs.ErrNotExist for a missing file; Write
// must replace a file completely or not at all.
type Store interface {
	List(ctx context.Context) ([]string, error)
	Read(ctx context.Context, name string) ([]byte, error)
	Write(ctx context.Context, name string, data []byte) error
}

// Result describes one round.
type Result struct {
	vault.MergeReport
	Published bool `json:"published"` // this device's file was updated
}

// Sync merges what the other devices published, then publishes this device's
// state if that changed anything.
func Sync(ctx context.Context, v *vault.Vault, s Store) (Result, error) {
	var res Result
	prefix, err := v.SyncFilePrefix()
	if err != nil {
		return res, err
	}
	files, err := fetch(ctx, s, prefix)
	if err != nil {
		return res, err
	}
	if res.MergeReport, err = v.MergeSync(files); err != nil {
		return res, err
	}
	err = publish(ctx, v, s, files, &res)
	return res, err
}

// Join connects this device to the others that share key.
func Join(ctx context.Context, v *vault.Vault, s Store, key []byte, deviceName string) (Result, error) {
	var res Result
	files, err := fetch(ctx, s, vault.SyncFilePrefix(key))
	if err != nil {
		return res, err
	}
	if res.MergeReport, err = v.JoinSync(key, deviceName, files); err != nil {
		return res, err
	}
	// Already joined: a failure from here on is repaired by the next Sync.
	err = publish(ctx, v, s, files, &res)
	return res, err
}

func fetch(ctx context.Context, s Store, prefix string) (map[string][]byte, error) {
	names, err := s.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not look for synced data: %w", err)
	}
	files := map[string][]byte{}
	for _, name := range names {
		if !vault.IsSyncFile(name, prefix) {
			continue
		}
		b, err := s.Read(ctx, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed since it was listed
		} else if err != nil {
			return nil, fmt.Errorf("could not read synced data: %w", err)
		}
		files[name] = b
	}
	return files, nil
}

func publish(ctx context.Context, v *vault.Vault, s Store, files map[string][]byte, res *Result) error {
	name, file, err := v.SyncFile(files)
	if err != nil || file == nil {
		return err
	}
	if err := s.Write(ctx, name, file); err != nil {
		return fmt.Errorf("could not save synced data: %w", err)
	}
	res.Published = true
	return nil
}
