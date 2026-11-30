package middleware

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// PrepareWandRoute resolves owned resource IDs before the normal model/channel
// policy checks. Only provider IDs from these lookups can reach TokenHub.
func PrepareWandRoute(c *gin.Context) {
	path := c.FullPath()
	ctx := c.Request.Context()
	owner := service.WandRequestOwner(c)
	route := &service.WandRoute{}
	switch {
	case path == constant.WandAssetsPath && c.Request.Method == http.MethodPost:
		var req dto.WandAssetRequest
		if !readWandManagementBody(c, &req, false) {
			return
		}
		if req.Action != "create" || len(req.AssetName) > 256 || len(req.GroupID) > 64 ||
			(req.AssetType != "Image" && req.AssetType != "Video" && req.AssetType != "Audio") {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "action=create and a valid asset_type are required")
			return
		}
		if !validWandMediaURL(req.URL) {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "url must be an allowed public HTTP or HTTPS media URL")
			return
		}
		realPerson := req.IsRealPerson != nil && *req.IsRealPerson
		if realPerson && req.GroupID == "" {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "group_id from completed liveness verification is required")
			return
		}
		route.Model, route.Asset = req.Model, &req
		if req.GroupID != "" {
			group, err := owner.GetGroup(ctx, req.GroupID, realPerson)
			if !checkWandLookup(c, err) {
				return
			}
			route.Group = group
			route.Bind(group.WandBinding)
			route.Model = common.GetStringIfEmpty(req.Model, group.Model)
		}
	case path == constant.WandLivenessPath && c.Request.Method == http.MethodPost:
		var req dto.WandLivenessRequest
		if !readWandManagementBody(c, &req, true) {
			return
		}
		if req.CallbackURL != "" {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "poll the liveness result using token_id")
			return
		}
		route.Model = req.Model
	case path == constant.WandAssetsPath+"/:id" || path == constant.WandLivenessPath+"/:id":
		kind := model.WandResourceAsset
		if path == constant.WandLivenessPath+"/:id" {
			kind = model.WandResourceLiveness
		}
		resource, err := owner.GetResource(ctx, kind, c.Param("id"))
		if !checkWandLookup(c, err) {
			return
		}
		route.Model, route.Query = resource.Model, resource
		route.Bind(resource.WandBinding)
	case path == constant.WandTasksPath && c.Request.Method == http.MethodPost:
		var req dto.WandVideoRequest
		if !strings.HasPrefix(c.ContentType(), "application/json") || common.UnmarshalBodyReusable(c, &req) != nil || req.Model == "" {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "a JSON body with model and content is required")
			return
		}
		route.NativeVideo, route.Content = &req, req.Content
	case c.Request.Method == http.MethodPost && (path == "/v1/videos" || path == "/v1/video/generations") && c.ContentType() == "application/json":
		var envelope struct {
			Metadata json.RawMessage `json:"metadata"`
		}
		if common.UnmarshalBodyReusable(c, &envelope) != nil || len(envelope.Metadata) == 0 {
			c.Next()
			return
		}
		// TaskSubmitReq also accepts metadata as a JSON-encoded string.
		var metadataString string
		if common.Unmarshal(envelope.Metadata, &metadataString) == nil && metadataString != "" {
			envelope.Metadata = []byte(metadataString)
		}
		var metadata struct {
			References json.RawMessage `json:"references"`
		}
		if common.Unmarshal(envelope.Metadata, &metadata) != nil || len(metadata.References) == 0 {
			c.Next()
			return
		}
		var references []struct {
			AssetID string `json:"asset_id"`
			Role    string `json:"role"`
		}
		if common.Unmarshal(metadata.References, &references) != nil || len(references) == 0 || len(references) > 12 {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "metadata.references must contain 1 to 12 asset references")
			return
		}
		for _, ref := range references {
			media := &dto.WandMediaURL{URL: "asset://" + ref.AssetID}
			item := dto.WandVideoContent{Role: ref.Role}
			switch ref.Role {
			case "reference_image":
				item.Type, item.ImageURL = "image_url", media
			case "reference_video":
				item.Type, item.VideoURL = "video_url", media
			case "reference_audio":
				item.Type, item.AudioURL = "audio_url", media
			default:
				abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid asset reference role")
				return
			}
			route.Content = append(route.Content, item)
		}
	default:
		c.Next()
		return
	}

	if route.NativeVideo != nil || len(route.Content) > 0 {
		if !resolveWandVideoContent(c, route, owner) {
			return
		}
	} else {
		route.Model = common.GetStringIfEmpty(strings.TrimSpace(route.Model), constant.WandDefaultModel)
	}
	if route.Binding != nil {
		route.AllowedChannels = map[int]struct{}{route.Binding.ChannelID: {}}
	} else {
		ids, err := model.EnabledWandChannelIDs(ctx)
		if !checkWandLookup(c, err) {
			return
		}
		route.AllowedChannels = make(map[int]struct{}, len(ids))
		for _, id := range ids {
			route.AllowedChannels[id] = struct{}{}
		}
	}
	common.SetContextKey(c, constant.ContextKeyWandRoute, route)
	c.Next()
}

func resolveWandVideoContent(c *gin.Context, route *service.WandRoute, owner model.WandOwner) bool {
	counts := make(map[string]int)
	mediaCount := 0
	valid := len(route.Content) > 0 && len(route.Content) <= 32
	for _, item := range route.Content {
		if !valid {
			break
		}
		var media *dto.WandMediaURL
		var assetType string
		counts[item.Role]++
		switch {
		case item.Type == "text" && strings.TrimSpace(item.Text) != "" && item.Role == "" && item.ImageURL == nil && item.VideoURL == nil && item.AudioURL == nil:
			counts["text"]++
			continue
		case item.Type == "image_url" && item.VideoURL == nil && item.AudioURL == nil && (item.Role == "reference_image" || item.Role == "first_frame" || item.Role == "last_frame"):
			media, assetType = item.ImageURL, "Image"
		case item.Type == "video_url" && item.Role == "reference_video" && item.ImageURL == nil && item.AudioURL == nil:
			media, assetType = item.VideoURL, "Video"
		case item.Type == "audio_url" && item.Role == "reference_audio" && item.ImageURL == nil && item.VideoURL == nil:
			media, assetType = item.AudioURL, "Audio"
		}
		if media == nil || item.Text != "" {
			valid = false
			break
		}
		mediaCount++
		if assetID, isAsset := strings.CutPrefix(media.URL, "asset://"); isAsset {
			if len(assetID) > 64 || assetID == "" || item.Role == "first_frame" || item.Role == "last_frame" {
				valid = false
				break
			}
			asset, err := owner.GetResource(c.Request.Context(), model.WandResourceAsset, assetID)
			if !checkWandLookup(c, err) {
				return false
			}
			if asset.Status != model.WandStatusDone {
				abortWithOpenAiMessage(c, http.StatusConflict, "the Wand asset is not ready")
				return false
			}
			if asset.AssetType != assetType || !route.Bind(asset.WandBinding) {
				abortWithOpenAiMessage(c, http.StatusBadRequest, "asset type or TokenHub credential does not match the other references")
				return false
			}
			media.URL = "asset://" + asset.UpstreamID
		} else if !validWandMediaURL(media.URL) {
			valid = false
		}
	}
	frameCount := counts["first_frame"] + counts["last_frame"]
	if !valid || mediaCount > 12 || counts["reference_image"] > 9 || counts["reference_video"] > 3 || counts["reference_audio"] > 3 ||
		counts["first_frame"] > 1 || counts["last_frame"] > 1 || (frameCount > 0 && frameCount != mediaCount) ||
		(route.NativeVideo != nil && counts["text"] == 0) {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid Wand video content or media roles")
		return false
	}
	return true
}

func validWandMediaURL(raw string) bool {
	if len(raw) > 8192 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && u.Fragment == "" &&
		service.ValidateSSRFProtectedFetchURL(raw) == nil
}

func readWandManagementBody(c *gin.Context, dst any, allowEmpty bool) bool {
	data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, service.WandManagementBodyLimit))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			abortWithOpenAiMessage(c, http.StatusRequestEntityTooLarge, "Wand request body exceeds the size limit")
		} else {
			abortWithOpenAiMessage(c, http.StatusBadRequest, "could not read the Wand request body")
		}
		return false
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 && allowEmpty {
		return true
	}
	if len(data) == 0 || data[0] != '{' || common.Unmarshal(data, dst) != nil {
		abortWithOpenAiMessage(c, http.StatusBadRequest, "invalid Wand request JSON")
		return false
	}
	return true
}

func checkWandLookup(c *gin.Context, err error) bool {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		abortWithOpenAiMessage(c, http.StatusNotFound, "Wand resource not found")
	} else if err != nil {
		abortWithOpenAiMessage(c, http.StatusInternalServerError, "could not load Wand resources")
	}
	return err == nil
}
