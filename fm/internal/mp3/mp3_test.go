// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package mp3

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"
)

// frame builds an MPEG-1 layer III frame header: 128 kbit/s, 44.1 kHz,
// stereo, no padding, so 417 bytes long.
func frame() []byte {
	f := make([]byte, 417)
	copy(f, []byte{0xFF, 0xFB, 0x90, 0x00})
	return f
}

func stream(frames int) []byte {
	var b bytes.Buffer
	for range frames {
		b.Write(frame())
	}
	return b.Bytes()
}

func id3(size int) []byte {
	tag := make([]byte, 10+size)
	copy(tag, "ID3\x03\x00\x00")
	tag[6] = byte(size >> 21 & 0x7F)
	tag[7] = byte(size >> 14 & 0x7F)
	tag[8] = byte(size >> 7 & 0x7F)
	tag[9] = byte(size & 0x7F)
	// Something that looks like a frame sync inside the tag, as cover art
	// often has: it must be skipped with the tag, not taken for audio.
	tag[20], tag[21] = 0xFF, 0xFB
	return tag
}

func TestConstantBitrate(t *testing.T) {
	data := append(id3(3000), stream(1000)...)
	d, err := ReadDuration(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	// Without a frame count, the length is the audio's bytes at the rate.
	want := time.Duration(1000 * 417 * 8 * int64(time.Second) / 128000)
	if d != want {
		t.Errorf("duration = %v, want %v", d, want)
	}
}

func TestXingFrameCount(t *testing.T) {
	info := frame()
	at := 4 + 32 // after the side information of a stereo MPEG-1 frame
	copy(info[at:], "Info")
	binary.BigEndian.PutUint32(info[at+4:], 1) // the frames field is present
	binary.BigEndian.PutUint32(info[at+8:], 100000)
	data := append(info, stream(10)...)
	d, err := ReadDuration(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	want := time.Duration(100000 * 1152 * int64(time.Second) / 44100)
	if d != want {
		t.Errorf("duration = %v, want %v from the frame count", d, want)
	}
}

func TestNotMP3(t *testing.T) {
	data := []byte("this is not audio at all, only text that goes on")
	_, err := ReadDuration(bytes.NewReader(data), int64(len(data)))
	if !errors.Is(err, ErrNotMP3) {
		t.Errorf("err = %v, want ErrNotMP3", err)
	}
}
