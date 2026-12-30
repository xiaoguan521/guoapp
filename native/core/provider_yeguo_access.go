package core

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Persisted yeguo line configuration so cold starts reuse the last
// working line instead of rediscovering through transit pages.
// The key/iv/sign_key are the site's public frontend configuration.

type yeguoAccessState struct {
	Version    int       `json:"version"`
	Base       string    `json:"base"`
	Site       string    `json:"site"`
	Key        string    `json:"key"`
	IV         string    `json:"iv"`
	SignKey    string    `json:"signKey"`
	Identifier string    `json:"identifier"`
	LoadedAt   time.Time `json:"loadedAt"`
}

func (d *Downloader) yeguoAccessFile() string {
	return filepath.Join(d.cfg.dataDir, "yeguo-access.json")
}

func (d *Downloader) loadYeguoAccess() *yeguoAccess {
	if d.cfg.dataDir == "" || d.cfg.YeguoURL != "" || d.cfg.YeguoAPIURL != "" {
		return nil
	}
	file, err := os.Open(d.yeguoAccessFile())
	if err != nil {
		return nil
	}
	defer file.Close()
	var state yeguoAccessState
	if json.NewDecoder(io.LimitReader(file, 16*1024)).Decode(&state) != nil || state.Version != 1 {
		return nil
	}
	if time.Since(state.LoadedAt) < 0 || time.Since(state.LoadedAt) >= 6*time.Hour {
		return nil
	}
	key, err1 := hex.DecodeString(state.Key)
	iv, err2 := hex.DecodeString(state.IV)
	signKey, err3 := hex.DecodeString(state.SignKey)
	if err1 != nil || err2 != nil || err3 != nil || len(iv) != 16 || len(signKey) == 0 {
		return nil
	}
	if validYeguoSite(state.Site) == "" || state.Base == "" || state.Identifier == "" {
		return nil
	}
	return &yeguoAccess{
		base: state.Base, site: state.Site, key: key, iv: iv,
		signKey: signKey, identifier: state.Identifier, loadedAt: state.LoadedAt,
	}
}

func (d *Downloader) saveYeguoAccess(access *yeguoAccess) {
	if d.cfg.dataDir == "" || access == nil {
		return
	}
	state := yeguoAccessState{
		Version: 1, Base: access.base, Site: access.site,
		Key: hex.EncodeToString(access.key), IV: hex.EncodeToString(access.iv),
		SignKey: hex.EncodeToString(access.signKey), Identifier: access.identifier,
		LoadedAt: access.loadedAt,
	}
	if os.MkdirAll(d.cfg.dataDir, 0o700) != nil {
		return
	}
	file, err := os.CreateTemp(d.cfg.dataDir, ".yeguo-access-*.tmp")
	if err != nil {
		return
	}
	defer os.Remove(file.Name())
	if json.NewEncoder(file).Encode(state) != nil {
		file.Close()
		return
	}
	if file.Close() != nil {
		return
	}
	_ = os.Rename(file.Name(), d.yeguoAccessFile())
}
