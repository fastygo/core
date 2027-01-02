package panel_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/fastygo/core/meta"
)

type backupPanelView struct {
	Roles         []meta.Role               `json:"roles,omitempty"`
	Users         []map[string]string       `json:"users,omitempty"`
	Activity      []meta.Activity           `json:"activity,omitempty"`
	Uploads       json.RawMessage           `json:"uploads"`
	Views         []meta.BackupView         `json:"views,omitempty"`
	Notifications []meta.BackupNotification `json:"notifications,omitempty"`
	Profiles      []meta.Profile            `json:"profiles,omitempty"`
	AppSettings   map[string]string         `json:"appSettings,omitempty"`
}

type backupPayloadView struct {
	Version   int                        `json:"version,omitempty"`
	Tenant    string                     `json:"tenant"`
	CreatedAt string                     `json:"createdAt,omitempty"`
	Datasets  map[string]json.RawMessage `json:"datasets"`
	Panel     backupPanelView            `json:"panel"`
}

type backupFileView struct {
	backupPayloadView
	SHA256 string `json:"sha256,omitempty"`
}

func checksumBackupView(p backupPayloadView) (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
