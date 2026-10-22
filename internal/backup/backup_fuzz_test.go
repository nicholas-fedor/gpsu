// Copyright (c) Nicholas Fedor 2026 <nick@nickfedor.com>
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"bytes"
	"compress/gzip"
	"errors"
	"reflect"
	"testing"
)

// FuzzDecode covers backup files that admins upload.
//
// The seed corpus is a backup of one of each thing it holds. It also holds
// the files TestDecodeRefuses covers: plain JSON, garbled JSON, an unknown
// field, and a newer format. Decoding must never panic. Every failure must wrap
// [ErrUnreadable]. A decoded backup must encode and decode to itself.
func FuzzDecode(f *testing.F) {
	file := testFile()

	var encoded bytes.Buffer

	err := file.Encode(&encoded)
	if err != nil {
		f.Fatal(err)
	}

	f.Add(encoded.Bytes())
	f.Add([]byte(`{"header":{}}`))

	for _, text := range []string{"{", `{"header":{"format":1},"passwords":[]}`, `{"header":{"format":2}}`} {
		var zipped bytes.Buffer

		writer := gzip.NewWriter(&zipped)
		_, _ = writer.Write([]byte(text))
		_ = writer.Close()

		f.Add(zipped.Bytes())
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		decoded, err := Decode(bytes.NewReader(data))
		if err != nil {
			if !errors.Is(err, ErrUnreadable) {
				t.Fatalf("error does not wrap ErrUnreadable: %v", err)
			}

			return
		}

		var again bytes.Buffer

		err = decoded.Encode(&again)
		if err != nil {
			t.Fatalf("encode a decoded backup: %v", err)
		}

		round, err := Decode(&again)
		if err != nil {
			t.Fatalf("decode an encoded backup: %v", err)
		}

		if !reflect.DeepEqual(decoded, round) {
			t.Fatalf("round trip changed the backup:\n%+v\n%+v", decoded, round)
		}
	})
}
