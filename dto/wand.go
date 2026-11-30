package dto

import "strings"

type WandAssetRequest struct {
	Model        string `json:"model,omitempty"`
	Action       string `json:"action"`
	URL          string `json:"url"`
	AssetType    string `json:"asset_type"`
	AssetName    string `json:"asset_name,omitempty"`
	GroupID      string `json:"group_id,omitempty"`
	IsRealPerson *bool  `json:"is_real_person,omitempty"`
}

type WandLivenessRequest struct {
	Model       string `json:"model,omitempty"`
	CallbackURL string `json:"callback_url,omitempty"`
}

type WandResourceResponse struct {
	ID        string `json:"id,omitempty"`
	TokenID   string `json:"token_id,omitempty"`
	GroupID   string `json:"group_id,omitempty"`
	Status    string `json:"status,omitempty"`
	URL       string `json:"url,omitempty"`
	H5Link    string `json:"h5_link,omitempty"`
	Message   string `json:"message,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

type WandMediaURL struct {
	URL string `json:"url"`
}

type WandVideoContent struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *WandMediaURL `json:"image_url,omitempty"`
	VideoURL *WandMediaURL `json:"video_url,omitempty"`
	AudioURL *WandMediaURL `json:"audio_url,omitempty"`
	Role     string        `json:"role,omitempty"`
}

type WandVideoRequest struct {
	Model      string             `json:"model"`
	Content    []WandVideoContent `json:"content"`
	Resolution string             `json:"resolution,omitempty"`
	Ratio      string             `json:"ratio,omitempty"`
	Duration   *int               `json:"duration,omitempty"`
}

type WandVideoResult struct {
	ID      string                  `json:"id"`
	Model   string                  `json:"model"`
	Status  string                  `json:"status"`
	Content *WandVideoResultContent `json:"content,omitempty"`
	Error   *WandVideoError         `json:"error,omitempty"`
}

type WandVideoResultContent struct {
	VideoURL string `json:"video_url"`
}

type WandVideoError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func IsWandVegaModel(name string) bool {
	return strings.HasPrefix(name, "wand-vega-video-")
}

func IsWandVegaProModel(name string) bool {
	return IsWandVegaModel(name) && strings.Contains(name, "-pro")
}
