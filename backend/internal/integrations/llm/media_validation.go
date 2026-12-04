package llm

import (
	"bytes"
	"encoding/binary"
	"image"

	"midr/backend/internal/domain"
)

func validateMedia(capability string, content []byte) (domain.MediaContent, error) {
	invalid := domain.ErrUpstreamInvalidResponse
	if len(content) == 0 || len(content) > domain.MaxMediaBytes {
		return domain.MediaContent{}, invalid
	}
	if capability == "audio" {
		if validMP3(content) {
			return domain.MediaContent{MIME: "audio/mpeg", Bytes: content}, nil
		}
		return domain.MediaContent{}, invalid
	}
	header, format, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil || (format != "png" && format != "jpeg") || header.Width <= 0 || header.Height <= 0 || header.Width > 16_000_000/header.Height {
		return domain.MediaContent{}, invalid
	}
	if _, _, err := image.Decode(bytes.NewReader(content)); err != nil {
		return domain.MediaContent{}, invalid
	}
	return domain.MediaContent{MIME: "image/" + format, Bytes: content}, nil
}

func validMP3(content []byte) bool {
	if bytes.HasPrefix(content, []byte("ID3")) {
		if len(content) < 10 || content[3] < 2 || content[3] > 4 || content[4] == 255 || binary.BigEndian.Uint32(content[6:10])&0x80808080 != 0 {
			return false
		}
		tagSize := int(content[6])<<21 | int(content[7])<<14 | int(content[8])<<7 | int(content[9])
		size := 10 + tagSize
		if content[3] == 4 && content[5]&0x10 != 0 {
			size += 10
		}
		if size >= len(content) {
			return false
		}
		content = content[size:]
	}
	frames := 0
	for len(content) > 0 {
		if len(content) == 128 && bytes.HasPrefix(content, []byte("TAG")) {
			break
		}
		size := mp3FrameSize(content)
		if size == 0 || size > len(content) {
			return false
		}
		frames++
		content = content[size:]
	}
	return frames >= 2
}

func mp3FrameSize(content []byte) int {
	if len(content) < 4 || content[0] != 0xff || content[1]&0xe6 != 0xe2 || content[3]&3 == 2 {
		return 0
	}
	version, bitrate, frequency := (content[1]>>3)&3, content[2]>>4, (content[2]>>2)&3
	if version == 1 || bitrate == 0 || bitrate == 15 || frequency == 3 {
		return 0
	}
	sampleRate := [...]int{44100, 48000, 32000}[frequency]
	padding := int((content[2] >> 1) & 1)
	if version == 3 {
		return 144000*[...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[bitrate]/sampleRate + padding
	}
	if version == 2 {
		sampleRate /= 2
	} else {
		sampleRate /= 4
	}
	return 72000*[...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[bitrate]/sampleRate + padding
}
