package file

type DuplicateDetectionResult struct {
	HasContentHash bool
	Matches        []*DuplicateMatch
}
