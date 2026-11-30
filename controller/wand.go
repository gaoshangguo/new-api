package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func WandResource(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	route := service.GetWandRoute(c)
	modelName := c.GetString("original_model")
	info := &relaycommon.RelayInfo{OriginModelName: modelName, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: modelName}}
	if err := helper.ModelMappedHelper(c, info, nil); err != nil || !dto.IsWandVegaProModel(info.UpstreamModelName) {
		videoProxyError(c, http.StatusBadRequest, "invalid_request_error", "a WAND Vega Pro model is required")
		return
	}
	if err := service.EnforceRelayScopeRateLimits(c, modelName, 0); err != nil {
		videoProxyError(c, http.StatusTooManyRequests, "rate_limit_exceeded", err.Error())
		return
	}
	release, err := service.AcquireRelayConcurrency(c)
	if err != nil {
		videoProxyError(c, http.StatusTooManyRequests, "rate_limit_exceeded", err.Error())
		return
	}
	defer release()

	owner := service.WandRequestOwner(c)
	resource := route.Query
	path := constant.WandLivenessPath
	var payload any
	if resource == nil {
		resource = &model.WandResource{
			UserID: owner.UserID, ProjectID: owner.ProjectID, Model: route.Model, Status: model.WandStatusWait,
			PublicGroup: model.NewWandResourceID("group"), CreatedAt: common.GetTimestamp(),
			WandBinding: model.NewWandBinding(c.GetInt("channel_id"), c.GetString("base_url"), c.GetString("channel_key")),
		}
		if route.Asset != nil {
			path = constant.WandAssetsPath
			asset := *route.Asset
			asset.Model = ""
			resource.Kind = model.WandResourceAsset
			resource.PublicID = model.NewWandResourceID("asset")
			resource.AssetType = asset.AssetType
			resource.RealPerson = asset.IsRealPerson != nil && *asset.IsRealPerson
			if route.Group != nil {
				resource.PublicGroup, resource.UpstreamGroup = route.Group.PublicGroup, route.Group.UpstreamGroup
				asset.GroupID = resource.UpstreamGroup
			}
			payload = asset
		} else {
			resource.Kind = model.WandResourceLiveness
			resource.PublicID = model.NewWandResourceID("liveness")
			payload = struct{}{}
		}
	} else {
		if resource.Kind == model.WandResourceAsset {
			path = constant.WandAssetsPath
		}
		path += "/" + resource.UpstreamID
	}

	result, status, err := service.CallWandResource(c, path, payload)
	if err != nil {
		switch status {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests:
			videoProxyError(c, status, "wand_upstream_error", "TokenHub rejected the Wand resource request")
		default:
			videoProxyError(c, http.StatusBadGateway, "wand_upstream_error", "could not complete the TokenHub resource request")
		}
		return
	}
	upstreamID := result.ID
	if resource.Kind == model.WandResourceLiveness {
		upstreamID = result.TokenID
	}
	if !validWandUpstreamID(upstreamID) || (result.GroupID != "" && !validWandUpstreamID(result.GroupID)) ||
		(resource.UpstreamGroup != "" && result.GroupID != "" && result.GroupID != resource.UpstreamGroup) ||
		(route.Query != nil && resource.UpstreamID != upstreamID) {
		videoProxyError(c, http.StatusBadGateway, "wand_upstream_error", "TokenHub returned inconsistent resource identifiers")
		return
	}

	response := dto.WandResourceResponse{RequestID: result.RequestID}
	if resource.Kind == model.WandResourceAsset {
		response.ID = resource.PublicID
	} else {
		response.TokenID = resource.PublicID
	}
	if route.Query == nil {
		if resource.Kind == model.WandResourceLiveness && result.H5Link == "" {
			videoProxyError(c, http.StatusBadGateway, "wand_upstream_error", "TokenHub did not return a liveness verification link")
			return
		}
		resource.UpstreamID = upstreamID
		resource.UpstreamGroup = common.GetStringIfEmpty(result.GroupID, resource.UpstreamGroup)
		if err := resource.Insert(c.Request.Context()); err != nil {
			videoProxyError(c, http.StatusInternalServerError, "server_error", "could not save the Wand resource")
			return
		}
		if resource.Kind == model.WandResourceAsset && resource.UpstreamGroup != "" {
			response.GroupID = resource.PublicGroup
		}
		if resource.Kind == model.WandResourceLiveness {
			response.H5Link = result.H5Link
		}
		c.JSON(http.StatusCreated, response)
		return
	}
	group := common.GetStringIfEmpty(result.GroupID, resource.UpstreamGroup)
	if (result.Status != model.WandStatusWait && result.Status != model.WandStatusDone && result.Status != model.WandStatusFail) ||
		(resource.Kind == model.WandResourceLiveness && result.Status == model.WandStatusDone && group == "") {
		videoProxyError(c, http.StatusBadGateway, "wand_upstream_error", "TokenHub returned an invalid resource status")
		return
	}
	if err := resource.RecordResult(c.Request.Context(), result.Status, group); err != nil {
		videoProxyError(c, http.StatusInternalServerError, "server_error", "could not save the Wand resource status")
		return
	}
	response.Status = resource.Status
	if resource.UpstreamGroup != "" && (resource.Kind == model.WandResourceAsset || resource.Status == model.WandStatusDone) {
		response.GroupID = resource.PublicGroup
	}
	if resource.Kind == model.WandResourceAsset && resource.Status == model.WandStatusDone && result.Status == model.WandStatusDone {
		response.URL = result.URL
	}
	if response.Status == model.WandStatusFail {
		response.Message = "TokenHub could not process this resource"
	}
	c.JSON(http.StatusOK, response)
}

func validWandUpstreamID(id string) bool {
	return len(id) != 0 && len(id) <= 128 && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_')
	}) == -1
}
