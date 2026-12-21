package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	configfile "github.com/wxbbb42/Copilot-Proxy-App/internal/config"
)

func restoreWorkBuddyBytes(path string, data []byte) error {
	if data == nil {
		return configfile.RemoveOptional(path)
	}
	return configfile.WriteAtomic(path, data)
}

func marshalWorkBuddyJournal(journal *workbuddyConfigJournal) ([]byte, error) {
	if journal == nil {
		return nil, nil
	}
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func publishWorkBuddyTransaction(targets []workbuddyConfigTarget, changed map[string]bool, encoded, before map[string][]byte,
	journalPath string, journalBefore, journalAfter []byte, publish func(string, []byte) error) error {
	written := []string{}
	rollback := func(commitErr error) error {
		errs := []error{commitErr}
		for _, path := range written {
			errs = append(errs, restoreWorkBuddyBytes(path, before[path]))
		}
		errs = append(errs, restoreWorkBuddyBytes(journalPath, journalBefore))
		return errors.Join(errs...)
	}
	for _, target := range targets {
		if !changed[target.Path] {
			continue
		}
		if err := publish(target.Path, encoded[target.Path]); err != nil {
			return rollback(err)
		}
		written = append(written, target.Path)
	}
	if bytes.Equal(journalBefore, journalAfter) {
		return nil
	}
	if journalAfter == nil {
		if err := configfile.RemoveOptional(journalPath); err != nil {
			return rollback(err)
		}
	} else if err := publish(journalPath, journalAfter); err != nil {
		return rollback(err)
	}
	return nil
}

func workbuddyLockPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".workbuddy.lock")
}

// Match WorkBuddy's proper-lockfile-compatible sidecar directory: stale after
// ten seconds, retry every 50 ms for at most two seconds. Our update is short,
// so it does not need the client's five-second refresh timer.
func withWorkBuddyLock(ctx context.Context, path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	lock := workbuddyLockPath(path)
	deadline := time.Now().Add(2 * time.Second)
	for {
		err := os.Mkdir(lock, 0700)
		if err == nil {
			defer os.Remove(lock)
			return fn()
		}
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, statErr := os.Stat(lock); statErr == nil && time.Since(info.ModTime()) > 10*time.Second {
			// proper-lockfile creates an empty directory. Never recurse or remove
			// a non-directory lookalike.
			if info.IsDir() {
				_ = os.Remove(lock)
				continue
			}
		}
		if time.Now().After(deadline) {
			return errors.New("WorkBuddy is updating models.json; try again")
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func withWorkBuddyLocks(ctx context.Context, targets []workbuddyConfigTarget, fn func() error) error {
	ordered := make([]workbuddyConfigTarget, 0, len(targets))
	seen := map[string]bool{}
	for _, target := range targets {
		key := workbuddyPathKey(target.Path)
		if !seen[key] {
			ordered = append(ordered, target)
			seen[key] = true
		}
	}
	slices.SortFunc(ordered, func(left, right workbuddyConfigTarget) int {
		return strings.Compare(workbuddyPathKey(left.Path), workbuddyPathKey(right.Path))
	})
	var acquire func(int) error
	acquire = func(index int) error {
		if index == len(ordered) {
			return fn()
		}
		return withWorkBuddyLock(ctx, ordered[index].Path, func() error { return acquire(index + 1) })
	}
	return acquire(0)
}
