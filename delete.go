//  Copyright (c) 2017 Couchbase, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// 		http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package vellum

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Delete writes a new FST to w with the specified keys removed.  Keys that are
// not present in the receiver are ignored.  The keys to delete do not need to
// be sorted, and duplicates are allowed.
//
// The surviving keys are streamed from the receiver's iterator directly into
// a new Builder in lexicographic order.  Values and key order are preserved.
// The receiver itself is not modified.
func (f *FST) Delete(w io.Writer, keys [][]byte) error {
	return f.DeleteWithOptions(w, nil, keys)
}

// DeleteWithOptions is like Delete, but allows the caller to control how the
// replacement FST is built.
func (f *FST) DeleteWithOptions(w io.Writer, opts *BuilderOpts,
	keys [][]byte) error {
	sortedKeys := sortedDeleteKeys(keys)

	itr, err := f.Iterator(nil, nil)
	if err == ErrIteratorDone {
		itr = nil
	} else if err != nil {
		return err
	}

	builder, err := New(w, opts)
	if err != nil {
		if itr != nil {
			_ = itr.Close()
		}
		return err
	}

	deleteIdx := 0
	for itr != nil {
		key, val := itr.Current()

		for deleteIdx < len(sortedKeys) &&
			bytes.Compare(sortedKeys[deleteIdx], key) < 0 {
			deleteIdx++
		}

		if deleteIdx < len(sortedKeys) &&
			bytes.Compare(sortedKeys[deleteIdx], key) == 0 {
			deleteIdx++
		} else {
			err = builder.Insert(key, val)
			if err != nil {
				_ = itr.Close()
				return err
			}
		}

		err = itr.Next()
		if err == ErrIteratorDone {
			break
		}
		if err != nil {
			_ = itr.Close()
			return err
		}
	}

	if itr != nil {
		err = itr.Close()
		if err != nil {
			return err
		}
	}

	return builder.Close()
}

// DeleteFile writes a compacted FST with the specified keys removed and
// atomically replaces path with it.  The replacement is built in a temporary
// file in the same directory, so a failure leaves the original file untouched.
// On success the receiver is reopened from the replacement file.
func (f *FST) DeleteFile(path string, keys [][]byte) error {
	return f.DeleteFileWithOptions(path, nil, keys)
}

// DeleteFileWithOptions is like DeleteFile, but allows the caller to control
// how the replacement FST is built.
func (f *FST) DeleteFileWithOptions(path string, opts *BuilderOpts,
	keys [][]byte) error {
	if path == "" {
		return &os.PathError{Op: "delete", Path: path, Err: os.ErrInvalid}
	}

	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	err = f.DeleteWithOptions(tmp, opts, keys)
	if err != nil {
		return err
	}

	err = tmp.Sync()
	if err != nil {
		return err
	}
	err = tmp.Close()
	if err != nil {
		return err
	}

	mode := os.FileMode(0o644)
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	err = os.Chmod(tmpName, mode)
	if err != nil {
		return err
	}

	replacement, err := open(tmpName)
	if err != nil {
		return err
	}
	renamed := false
	defer func() {
		if !renamed {
			_ = replacement.Close()
		}
	}()

	err = os.Rename(tmpName, path)
	if err != nil {
		return err
	}
	renamed = true
	committed = true

	oldCloser := f.f
	*f = *replacement
	if oldCloser != nil {
		err = oldCloser.Close()
		if err != nil {
			return err
		}
	}

	return nil
}

func sortedDeleteKeys(keys [][]byte) [][]byte {
	if len(keys) == 0 {
		return nil
	}

	rv := make([][]byte, len(keys))
	copy(rv, keys)
	sort.Slice(rv, func(i, j int) bool {
		return bytes.Compare(rv[i], rv[j]) < 0
	})

	// Collapse duplicates without allocating another backing array.  The
	// slice still references the caller's keys, which are only read.
	unique := rv[:1]
	for _, key := range rv[1:] {
		if bytes.Compare(key, unique[len(unique)-1]) != 0 {
			unique = append(unique, key)
		}
	}
	return unique
}
