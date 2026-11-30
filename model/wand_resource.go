package model

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
)

const (
	WandResourceAsset    = "asset"
	WandResourceLiveness = "liveness"
	WandStatusWait       = "WAIT"
	WandStatusDone       = "DONE"
	WandStatusFail       = "FAIL"
)

// WandBinding identifies the exact TokenHub credential and endpoint that own an asset.
// A fingerprint survives key reordering and keeps credentials out of resource records.
type WandBinding struct {
	ChannelID   int    `json:"channel_id"`
	Fingerprint string `json:"fingerprint" gorm:"size:64;not null"`
}

func WandBaseURL(baseURL string) string {
	baseURL = strings.TrimRight(baseURL, "/")
	if baseURL == "" || baseURL == constant.ChannelBaseURLs[constant.ChannelTypeTencent] {
		return constant.WandTokenHubBaseURL
	}
	return baseURL
}

func NewWandBinding(channelID int, baseURL, apiKey string) WandBinding {
	return WandBinding{ChannelID: channelID, Fingerprint: hex.EncodeToString(common.Sha256Raw([]byte(WandBaseURL(baseURL) + "\x00" + apiKey)))}
}

func (b WandBinding) ResolveKey(channel *Channel) (string, int, error) {
	if channel.Id == b.ChannelID && channel.Type == constant.ChannelTypeTencent && channel.Status == common.ChannelStatusEnabled {
		keys := []string{channel.Key}
		if channel.ChannelInfo.IsMultiKey {
			keys = channel.GetKeys()
		}
		for index, key := range keys {
			if status, set := channel.ChannelInfo.MultiKeyStatusList[index]; channel.ChannelInfo.IsMultiKey && set && status != common.ChannelStatusEnabled {
				continue
			}
			if key != "" && NewWandBinding(channel.Id, channel.GetBaseURL(), key) == b {
				return key, index, nil
			}
		}
	}
	return "", 0, errors.New("the TokenHub credential bound to this resource is unavailable")
}

type WandResource struct {
	PublicID      string `gorm:"primaryKey;size:64"`
	UserID        int    `gorm:"not null;index:idx_wand_resource_group"`
	ProjectID     int    `gorm:"not null;index:idx_wand_resource_group"`
	Kind          string `gorm:"size:16;not null"`
	PublicGroup   string `gorm:"size:64;index:idx_wand_resource_group"`
	UpstreamID    string `gorm:"size:128;not null"`
	UpstreamGroup string `gorm:"size:128"`
	Model         string `gorm:"size:255;not null"`
	Status        string `gorm:"size:16;not null"`
	AssetType     string `gorm:"size:16"`
	RealPerson    bool
	WandBinding   `gorm:"embedded"`
	CreatedAt     int64
}

func NewWandResourceID(prefix string) string {
	return prefix + "-" + rand.Text()
}

type WandOwner struct {
	UserID    int
	ProjectID int
}

func EnabledWandChannelIDs(ctx context.Context) ([]int, error) {
	var ids []int
	err := DB.WithContext(ctx).Model(&Channel{}).Where("type = ? AND status = ?", constant.ChannelTypeTencent, common.ChannelStatusEnabled).Pluck("id", &ids).Error
	return ids, err
}

func (o WandOwner) GetResource(ctx context.Context, kind, id string) (*WandResource, error) {
	var resource WandResource
	err := DB.WithContext(ctx).Where("user_id = ? AND project_id = ? AND kind = ? AND public_id = ?", o.UserID, o.ProjectID, kind, id).First(&resource).Error
	return &resource, err
}

func (o WandOwner) GetGroup(ctx context.Context, id string, realPerson bool) (*WandResource, error) {
	var resource WandResource
	query := DB.WithContext(ctx).Where("user_id = ? AND project_id = ? AND public_group = ? AND upstream_group <> ''", o.UserID, o.ProjectID, id)
	if realPerson {
		query = query.Where("kind = ? AND status = ?", WandResourceLiveness, WandStatusDone)
	} else {
		query = query.Where("kind = ? AND real_person = ?", WandResourceAsset, false)
	}
	err := query.First(&resource).Error
	return &resource, err
}

func (r *WandResource) Insert(ctx context.Context) error {
	return DB.WithContext(ctx).Create(r).Error
}

// RecordResult preserves a terminal result when concurrent polls finish out of order.
func (r *WandResource) RecordResult(ctx context.Context, status, group string) error {
	if r.Status == WandStatusWait && status != WandStatusWait {
		result := DB.WithContext(ctx).Model(r).Where("status = ?", WandStatusWait).
			Updates(map[string]any{"status": status, "upstream_group": group})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 0 {
			r.Status, r.UpstreamGroup = status, group
			return nil
		}
		return DB.WithContext(ctx).First(r, "public_id = ?", r.PublicID).Error
	}
	return nil
}
