package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaydto "github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

const WandManagementBodyLimit = 1 << 20

// WandRoute carries the resolved request and its channel constraint through distribution and retries.
type WandRoute struct {
	AllowedChannels map[int]struct{}
	Binding         *model.WandBinding
	Content         []dto.WandVideoContent
	NativeVideo     *dto.WandVideoRequest
	Asset           *dto.WandAssetRequest
	Query           *model.WandResource
	Group           *model.WandResource
	Model           string
}

func GetWandRoute(c *gin.Context) *WandRoute {
	route, _ := common.GetContextKeyType[*WandRoute](c, constant.ContextKeyWandRoute)
	return route
}

func WandRequestOwner(c *gin.Context) model.WandOwner {
	owner := model.WandOwner{UserID: c.GetInt("id")}
	if policy, _ := common.GetContextKeyType[*model.BusinessProjectRuntimePolicy](c, constant.ContextKeyBusinessProjectRuntime); policy != nil {
		owner.ProjectID = policy.ProjectId
	}
	return owner
}

func CanAccessWandTask(c *gin.Context, task *model.Task) bool {
	return task.PrivateData.WandBinding == nil || task.PrivateData.WandProjectID == WandRequestOwner(c).ProjectID
}

func (r *WandRoute) AllowsChannel(id int) bool {
	if r == nil {
		return true
	}
	_, ok := r.AllowedChannels[id]
	return ok
}

func WandChannelAllowed(c *gin.Context, id int) bool {
	route := GetWandRoute(c)
	if route == nil {
		return true
	}
	project, _ := common.GetContextKeyType[*model.BusinessProjectRuntimePolicy](c, constant.ContextKeyBusinessProjectRuntime)
	if !route.AllowsChannel(id) || !project.AllowsChannel(id) {
		return false
	}
	for _, read := range []func(*gin.Context) (map[int]struct{}, error){contextChannelAllowlist, aliasChannelAllowlist} {
		ids, err := read(c)
		if err != nil {
			return false
		}
		if _, allowed := ids[id]; len(ids) > 0 && !allowed {
			return false
		}
	}
	return true
}

func (r *WandRoute) Bind(binding model.WandBinding) bool {
	if r.Binding != nil && *r.Binding != binding {
		return false
	}
	r.Binding = &binding
	return true
}

// CallWandResource sends typed management requests to the operator-configured
// TokenHub endpoint. User-supplied media URLs are sent as data for registration.
func CallWandResource(c *gin.Context, path string, payload any) (dto.WandResourceResponse, int, error) {
	var result dto.WandResourceResponse
	ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
	defer cancel()
	var body []byte
	if payload != nil {
		var err error
		body, err = common.Marshal(payload)
		if err != nil {
			return result, 0, err
		}
	}
	baseURL := model.WandBaseURL(common.GetContextKeyString(c, constant.ContextKeyChannelBaseUrl))
	req, err := http.NewRequestWithContext(ctx, c.Request.Method, baseURL+path, bytes.NewReader(body))
	if err != nil {
		return result, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+common.GetContextKeyString(c, constant.ContextKeyChannelKey))
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	settings, _ := common.GetContextKeyType[relaydto.ChannelSettings](c, constant.ContextKeyChannelSetting)
	client, err := GetHttpClientWithProxySettings(settings.Proxy, settings)
	if err != nil {
		return result, 0, err
	}
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := noRedirect.Do(req)
	if err != nil {
		return result, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return result, resp.StatusCode, errors.New("TokenHub rejected the resource request")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, WandManagementBodyLimit+1))
	if err != nil {
		return result, 0, err
	}
	if len(data) > WandManagementBodyLimit {
		return result, 0, errors.New("TokenHub resource response exceeds the size limit")
	}
	if err := common.Unmarshal(data, &result); err != nil {
		return result, 0, err
	}
	return result, resp.StatusCode, nil
}
