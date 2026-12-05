package uploadcore

import "fmt"

const (
	AlbumBatchSize = 500
	AlbumLimit = 20000
)

type AlbumChunk struct {
	Name           string
	Batch          []string
	IsFirstOfAlbum bool
}

func PlanAlbumBatches(mediaKeys []string, baseName string) []AlbumChunk {
	var plan []AlbumChunk
	albumCounter := 0
	split := len(mediaKeys) > AlbumLimit

	for i := 0; i < len(mediaKeys); i += AlbumLimit {
		end := min(i+AlbumLimit, len(mediaKeys))
		albumCounter++
		name := baseName
		if split {
			name = fmt.Sprintf("%s (%d)", baseName, albumCounter)
		}
		for j := i; j < end; j += AlbumBatchSize {
			batchEnd := min(j+AlbumBatchSize, end)
			plan = append(plan, AlbumChunk{
				Name:           name,
				Batch:          mediaKeys[j:batchEnd],
				IsFirstOfAlbum: j == i,
			})
		}
	}
	return plan
}
