package wire

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"rtcstress/internal/worker"
	"sort"
)

func AudioVersion(assets []worker.AudioAsset) string {
	assets = append([]worker.AudioAsset{}, assets...)
	sort.Slice(assets, func(i, j int) bool { return assets[i].ID < assets[j].ID })
	data, _ := json.Marshal(assets)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
