package exp

import "fmt"

type InsertResolution int

const (
	IgnoreResolution InsertResolution = iota + 1
	ReplaceResolution
)

var insertResolutionNames = map[InsertResolution]string{
	IgnoreResolution:  "IGNORE",
	ReplaceResolution: "REPLACE",
}

func (r InsertResolution) IsValid() bool {
	_, ok := insertResolutionNames[r]
	return ok
}

func (r InsertResolution) String() string {
	if name, ok := insertResolutionNames[r]; ok {
		return name
	}
	return fmt.Sprintf("%d", r)
}
