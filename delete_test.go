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
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestDelete(t *testing.T) {
	values := map[string]uint64{
		"":       11,
		"ant":    22,
		"bee":    33,
		"cat":    44,
		"dog":    0,
		"eel":    66,
		"fox":    77,
		"zebra":  88,
		"zzzzzz": 99,
	}

	src := deleteTestBuildFST(t, values)
	defer func() {
		if err := src.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	deletes := [][]byte{
		[]byte("cat"),
		[]byte("not-present"),
		[]byte("eel"),
		[]byte("cat"),
		[]byte(""),
	}

	var out bytes.Buffer
	err := src.Delete(&out, deletes)
	if err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	got := deleteTestLoadFST(t, out.Bytes())
	defer func() {
		if err := got.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	want := map[string]uint64{
		"ant":    22,
		"bee":    33,
		"dog":    0,
		"fox":    77,
		"zebra":  88,
		"zzzzzz": 99,
	}

	for key, wantVal := range values {
		val, exists, err := got.Get([]byte(key))
		if err != nil {
			t.Fatalf("get %q failed: %v", key, err)
		}
		_, wantExists := want[key]
		if exists != wantExists {
			t.Fatalf("get %q exists = %t, want %t", key, exists, wantExists)
		}
		if exists && val != wantVal {
			t.Fatalf("get %q value = %d, want %d", key, val, wantVal)
		}
	}

	if got.Len() != len(want) {
		t.Fatalf("Len() = %d, want %d", got.Len(), len(want))
	}

	// The iterator must retain lexicographic order and original values.
	var gotPairs []deleteTestKV
	itr, err := got.Iterator(nil, nil)
	for err == nil {
		key, val := itr.Current()
		gotPairs = append(gotPairs, deleteTestKV{key: append([]byte(nil), key...), val: val})
		err = itr.Next()
	}
	if err != ErrIteratorDone {
		t.Fatalf("iterator error: %v", err)
	}

	var wantPairs []deleteTestKV
	keys := make([]string, 0, len(want))
	for key := range want {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		wantPairs = append(wantPairs, deleteTestKV{key: []byte(key), val: want[key]})
	}

	if !reflect.DeepEqual(gotPairs, wantPairs) {
		t.Fatalf("pairs = %#v, want %#v", gotPairs, wantPairs)
	}

	// The receiver is left unchanged.
	val, exists, err := src.Get([]byte("cat"))
	if err != nil {
		t.Fatalf("source get failed: %v", err)
	}
	if !exists || val != 44 {
		t.Fatalf("source get cat = (%d, %t), want (44, true)", val, exists)
	}
}

func TestDeleteThousand(t *testing.T) {
	values := make(map[string]uint64, len(thousandTestWords))
	for i, word := range thousandTestWords {
		values[word] = uint64(i)
	}

	src := deleteTestBuildFST(t, values)
	defer func() {
		if err := src.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	var deletes [][]byte
	want := make(map[string]uint64, len(values))
	for key, val := range values {
		want[key] = val
	}
	for i, word := range thousandTestWords {
		if i%3 != 0 {
			continue
		}
		deletes = append(deletes, []byte(word))
		delete(want, word)
	}
	deletes = append(deletes, []byte("not-a-word"))

	var out bytes.Buffer
	err := src.Delete(&out, deletes)
	if err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	got := deleteTestLoadFST(t, out.Bytes())
	defer func() {
		if err := got.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	if got.Len() != len(want) {
		t.Fatalf("Len() = %d, want %d", got.Len(), len(want))
	}

	var gotPairs []deleteTestKV
	itr, err := got.Iterator(nil, nil)
	for err == nil {
		key, val := itr.Current()
		gotPairs = append(gotPairs, deleteTestKV{
			key: append([]byte(nil), key...),
			val: val,
		})
		err = itr.Next()
	}
	if err != ErrIteratorDone {
		t.Fatalf("iterator error: %v", err)
	}

	var wantPairs []deleteTestKV
	keys := make([]string, 0, len(want))
	for key := range want {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		wantPairs = append(wantPairs, deleteTestKV{key: []byte(key), val: want[key]})
	}
	if !reflect.DeepEqual(gotPairs, wantPairs) {
		t.Fatal("surviving key order or values changed")
	}
}

func TestDeleteAll(t *testing.T) {
	values := map[string]uint64{
		"a": 1,
		"b": 2,
		"c": 3,
	}
	src := deleteTestBuildFST(t, values)
	defer func() {
		if err := src.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	var out bytes.Buffer
	err := src.Delete(&out, [][]byte{[]byte("a"), []byte("b"), []byte("c")})
	if err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	got := deleteTestLoadFST(t, out.Bytes())
	defer func() {
		if err := got.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	if got.Len() != 0 {
		t.Fatalf("Len() = %d, want 0", got.Len())
	}
	for key := range values {
		exists, err := got.Contains([]byte(key))
		if err != nil {
			t.Fatalf("contains %q failed: %v", key, err)
		}
		if exists {
			t.Fatalf("contains %q = true, want false", key)
		}
	}

	itr, err := got.Iterator(nil, nil)
	if err != ErrIteratorDone {
		t.Fatalf("iterator error = %v, want ErrIteratorDone", err)
	}
	if itr != nil {
		_ = itr.Close()
	}
}

func TestDeleteWriterError(t *testing.T) {
	values := make(map[string]uint64, len(thousandTestWords))
	for i, word := range thousandTestWords {
		values[word] = uint64(i)
	}
	src := deleteTestBuildFST(t, values)
	defer func() {
		if err := src.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	err := src.Delete(&deleteLimitedWriter{limit: 128}, nil)
	if !errors.Is(err, errDeleteWriteLimit) {
		t.Fatalf("delete error = %v, want %v", err, errDeleteWriteLimit)
	}
}

func TestDeleteFile(t *testing.T) {
	values := map[string]uint64{
		"apple":  1,
		"banana": 2,
		"cherry": 3,
		"date":   4,
	}

	path := filepath.Join(t.TempDir(), "test.fst")
	deleteTestBuildFSTFile(t, path, values)

	fst, err := Open(path)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer func() {
		if err := fst.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	err = fst.DeleteFile(path, [][]byte{[]byte("banana"), []byte("date")})
	if err != nil {
		t.Fatalf("delete file failed: %v", err)
	}

	if _, exists, err := fst.Get([]byte("banana")); err != nil {
		t.Fatal(err)
	} else if exists {
		t.Fatal("banana still exists")
	}
	if val, exists, err := fst.Get([]byte("apple")); err != nil {
		t.Fatal(err)
	} else if !exists || val != 1 {
		t.Fatalf("apple = (%d, %t), want (1, true)", val, exists)
	}
	if val, exists, err := fst.Get([]byte("cherry")); err != nil {
		t.Fatal(err)
	} else if !exists || val != 3 {
		t.Fatalf("cherry = (%d, %t), want (3, true)", val, exists)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("unexpected directory contents: %v", entries)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen failed: %v", err)
	}
	defer func() {
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	if reopened.Len() != 2 {
		t.Fatalf("reopened Len() = %d, want 2", reopened.Len())
	}
}

func TestDeleteFileFailureLeavesOriginal(t *testing.T) {
	values := map[string]uint64{
		"a": 1,
		"b": 2,
	}
	path := filepath.Join(t.TempDir(), "test.fst")
	deleteTestBuildFSTFile(t, path, values)

	fst, err := Open(path)
	if err != nil {
		t.Fatalf("open failed: %v", err)
	}
	defer func() {
		if err := fst.Close(); err != nil {
			t.Fatal(err)
		}
	}()

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// An invalid encoder makes the replacement fail after the temporary file
	// has already been created.
	err = fst.DeleteFileWithOptions(path, &BuilderOpts{Encoder: 999}, nil)
	if err == nil {
		t.Fatal("expected delete file to fail")
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("original file changed after failed delete")
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("unexpected directory contents: %v", entries)
	}
}

type deleteTestKV struct {
	key []byte
	val uint64
}

var errDeleteWriteLimit = errors.New("write limit reached")

type deleteLimitedWriter struct {
	limit int
}

func (w *deleteLimitedWriter) Write(p []byte) (int, error) {
	if w.limit <= 0 {
		return 0, errDeleteWriteLimit
	}
	if len(p) > w.limit {
		n := w.limit
		w.limit = 0
		return n, errDeleteWriteLimit
	}
	w.limit -= len(p)
	return len(p), nil
}

func deleteTestBuildFST(t *testing.T, values map[string]uint64) *FST {
	t.Helper()

	var buf bytes.Buffer
	builder, err := New(&buf, nil)
	if err != nil {
		t.Fatalf("new builder failed: %v", err)
	}
	if err := insertStringMap(builder, values); err != nil {
		t.Fatalf("insert failed: %v", err)
	}
	if err := builder.Close(); err != nil {
		t.Fatalf("close builder failed: %v", err)
	}

	return deleteTestLoadFST(t, buf.Bytes())
}

func deleteTestLoadFST(t *testing.T, data []byte) *FST {
	t.Helper()

	fst, err := Load(data)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	return fst
}

func deleteTestBuildFSTFile(t *testing.T, path string, values map[string]uint64) {
	t.Helper()

	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	builder, err := New(f, nil)
	if err != nil {
		_ = f.Close()
		t.Fatalf("new builder failed: %v", err)
	}
	if err := insertStringMap(builder, values); err != nil {
		_ = f.Close()
		t.Fatalf("insert failed: %v", err)
	}
	if err := builder.Close(); err != nil {
		_ = f.Close()
		t.Fatalf("close builder failed: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file failed: %v", err)
	}
}

var _ io.Writer = (*deleteLimitedWriter)(nil)
