package llm

import (
	"encoding/binary"
	"net/http"

	"midr/backend/internal/domain"
)

func validateMP4(content []byte) (domain.MediaContent, error) {
	if http.DetectContentType(content) != "video/mp4" {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	var hasMovie, hasData bool
	for remaining := content; len(remaining) > 0; {
		if len(remaining) < 8 {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		size := uint64(binary.BigEndian.Uint32(remaining))
		header := uint64(8)
		switch size {
		case 0:
			size = uint64(len(remaining))
		case 1:
			header = 16
			if uint64(len(remaining)) < header {
				return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
			}
			size = binary.BigEndian.Uint64(remaining[8:16])
		}
		if size < header || size > uint64(len(remaining)) {
			return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
		}
		if size > header {
			switch string(remaining[4:8]) {
			case "moov":
				hasMovie = true
			case "mdat":
				hasData = true
			}
		}
		remaining = remaining[size:]
	}
	if !hasMovie || !hasData {
		return domain.MediaContent{}, domain.ErrUpstreamInvalidResponse
	}
	return domain.MediaContent{MIME: "video/mp4", Bytes: content}, nil
}
