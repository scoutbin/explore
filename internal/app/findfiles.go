package app

import (
	"strconv"

	"github.com/scoutbin/explore/internal/output"
	"github.com/scoutbin/explore/internal/text"
	"github.com/scoutbin/explore/internal/walk"
)

// fileResult is a result of find --files in a JSON document.
type fileResult struct {
	Ref  string `json:"ref"`
	Path string `json:"path"`
	Tier string `json:"tier"`
	Lang string `json:"lang,omitempty"`
	Size int64  `json:"size"`
}

// filePiece renders a file the walk listed: its path, then its language or the
// text marker, then its size in bytes.
func filePiece(f walk.File) (piece, error) {
	j := fileResult{Ref: f.Path, Path: f.Path, Tier: fileTier(f, nil), Lang: f.Lang, Size: f.Size}
	kind := " " + f.Lang
	if f.Lang == "" {
		kind = output.Marker(j.Tier)
	}
	raw, err := output.Raw(j)
	if err != nil {
		return piece{}, err
	}
	return piece{ref: j.Ref, text: text.Escape(f.Path) + kind + " " + strconv.FormatInt(f.Size, 10) + " B\n", json: raw}, nil
}
