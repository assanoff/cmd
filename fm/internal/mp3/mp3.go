// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package mp3 reads how long an MP3 file plays from its headers alone.
//
// Asking ffprobe costs a process per file — about a tenth of a second on
// Windows, twenty seconds for a library of two hundred episodes — and a feed
// built on request cannot spend that. The answer is in the first few
// kilobytes: the Xing, Info or VBRI frame every encoder in this setup writes
// (LAME, ffmpeg, yt-dlp through ffmpeg) counts the frames, and a frame is a
// fixed number of samples. A file without one is constant bitrate, and its
// length follows from its size.
package mp3

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"time"
)

// ErrNotMP3 is returned for a file in which no MPEG audio frame is found.
var ErrNotMP3 = errors.New("no MPEG audio frame found")

// Duration reports how long the file at path plays.
func Duration(path string) (time.Duration, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return ReadDuration(f, info.Size())
}

// scanLimit bounds the search for the first frame. An ID3 tag is skipped by
// its declared size, so this only has to cover junk between tag and audio.
const scanLimit = 256 << 10

// ReadDuration reports how long the MP3 stream of size bytes in r plays.
func ReadDuration(r io.ReaderAt, size int64) (time.Duration, error) {
	start, err := audioStart(r, size)
	if err != nil {
		return 0, err
	}

	buf := make([]byte, min(int64(scanLimit), size-start))
	n, err := r.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	buf = buf[:n]

	at, h, ok := firstFrame(buf)
	if !ok {
		return 0, ErrNotMP3
	}

	if frames, ok := vbrFrames(buf[at:], h); ok {
		return h.samples(frames), nil
	}

	// No VBR header: constant bitrate, so the audio bytes over the rate.
	end := size
	if hasID3v1(r, size) {
		end -= 128
	}
	bytes := end - start - int64(at)
	return time.Duration(bytes * 8 * int64(time.Second) / int64(h.bitrate)), nil
}

// audioStart skips an ID3v2 tag, which holds the cover art and can run to
// megabytes; its size is in its header.
func audioStart(r io.ReaderAt, size int64) (int64, error) {
	var hdr [10]byte
	if size < int64(len(hdr)) {
		return 0, ErrNotMP3
	}
	if _, err := r.ReadAt(hdr[:], 0); err != nil {
		return 0, err
	}
	if string(hdr[:3]) != "ID3" {
		return 0, nil
	}
	n := int64(hdr[6])<<21 | int64(hdr[7])<<14 | int64(hdr[8])<<7 | int64(hdr[9])
	n += 10
	if hdr[5]&0x10 != 0 { // a footer follows the tag
		n += 10
	}
	if n >= size {
		return 0, ErrNotMP3
	}
	return n, nil
}

func hasID3v1(r io.ReaderAt, size int64) bool {
	if size < 128 {
		return false
	}
	var tag [3]byte
	_, err := r.ReadAt(tag[:], size-128)
	return err == nil && string(tag[:]) == "TAG"
}

// header is the part of a frame header the arithmetic needs.
type header struct {
	mpeg1      bool
	layer      int // 1, 2 or 3
	bitrate    int // bits per second
	sampleRate int
	padding    int
	mono       bool
}

var (
	// Bitrates in kbit/s by index, for MPEG-1 layers I, II, III and for
	// MPEG-2/2.5 layer I and layers II/III.
	bitratesV1 = [3][16]int{
		{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
		{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
		{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
	}
	bitratesV2 = [2][16]int{
		{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
		{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	}
	sampleRates = map[int][3]int{
		3: {44100, 48000, 32000}, // MPEG-1
		2: {22050, 24000, 16000}, // MPEG-2
		0: {11025, 12000, 8000},  // MPEG-2.5
	}
)

// parseHeader reads a frame header, rejecting anything a real frame cannot
// hold: a sync word is only eleven bits and turns up in cover art and junk.
func parseHeader(b []byte) (header, bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return header{}, false
	}
	version := int(b[1]>>3) & 3
	layerBits := int(b[1]>>1) & 3
	brIndex := int(b[2] >> 4)
	srIndex := int(b[2]>>2) & 3
	if version == 1 || layerBits == 0 || brIndex == 0 || brIndex == 15 || srIndex == 3 {
		return header{}, false
	}
	h := header{
		mpeg1:   version == 3,
		layer:   4 - layerBits,
		padding: int(b[2]>>1) & 1,
		mono:    b[3]>>6 == 3,
	}
	h.sampleRate = sampleRates[version][srIndex]
	if h.mpeg1 {
		h.bitrate = bitratesV1[h.layer-1][brIndex] * 1000
	} else {
		h.bitrate = bitratesV2[min(h.layer-1, 1)][brIndex] * 1000
	}
	return h, true
}

// samplesPerFrame is fixed by the version and layer.
func (h header) samplesPerFrame() int {
	switch {
	case h.layer == 1:
		return 384
	case h.layer == 3 && !h.mpeg1:
		return 576
	default:
		return 1152
	}
}

func (h header) frameLen() int {
	if h.layer == 1 {
		return (12*h.bitrate/h.sampleRate + h.padding) * 4
	}
	return h.samplesPerFrame()/8*h.bitrate/h.sampleRate + h.padding
}

func (h header) samples(frames int64) time.Duration {
	n := frames * int64(h.samplesPerFrame())
	return time.Duration(n * int64(time.Second) / int64(h.sampleRate))
}

// firstFrame finds the first header that a second valid header follows at
// the distance the first one names.
func firstFrame(b []byte) (int, header, bool) {
	for i := 0; i+4 <= len(b); i++ {
		h, ok := parseHeader(b[i:])
		if !ok {
			continue
		}
		next := i + h.frameLen()
		if next+4 > len(b) {
			// The buffer ends before the next frame: a tiny file, trust it.
			return i, h, true
		}
		if _, ok := parseHeader(b[next:]); ok {
			return i, h, true
		}
	}
	return 0, header{}, false
}

// vbrFrames reads the frame count from a Xing or Info header, which sits
// after the side information of the first frame, or from a VBRI header,
// which sits 32 bytes after its header.
func vbrFrames(frame []byte, h header) (int64, bool) {
	side := 17
	switch {
	case h.mpeg1 && !h.mono:
		side = 32
	case !h.mpeg1 && h.mono:
		side = 9
	}
	if at := 4 + side; len(frame) >= at+12 {
		tag := string(frame[at : at+4])
		flags := binary.BigEndian.Uint32(frame[at+4:])
		if (tag == "Xing" || tag == "Info") && flags&1 != 0 {
			n := int64(binary.BigEndian.Uint32(frame[at+8:]))
			return n, n > 0
		}
	}
	if at := 4 + 32; len(frame) >= at+18 && string(frame[at:at+4]) == "VBRI" {
		n := int64(binary.BigEndian.Uint32(frame[at+14:]))
		return n, n > 0
	}
	return 0, false
}
