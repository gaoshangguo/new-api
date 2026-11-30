package router

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestWandResourcesAndVideoUseOwnedReferencesAndOriginalCredential(t *testing.T) {
	setupRelayRouterTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.WandResource{}, &model.Channel{}, &model.Task{}, &model.Log{},
		&model.ModelAlias{}, &model.Company{}, &model.BusinessProject{}, &model.BusinessProjectBudgetReservation{}, &model.UserSubscription{}, &model.PriceVersion{},
		&model.UserLowBalanceState{}))
	oldCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = oldCache })
	oldCritical := common.CriticalRateLimitEnable
	common.CriticalRateLimitEnable = true
	t.Cleanup(func() { common.CriticalRateLimitEnable = oldCritical })
	oldTaskQueryLimit := constant.TaskQueryLimit
	constant.TaskQueryLimit = 1000
	t.Cleanup(func() { constant.TaskQueryLimit = oldTaskQueryLimit })
	service.InitHttpClient()
	oldBilling := make(map[string]string)
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		if strings.HasPrefix(key, "billing_setting.") || key == "group_ratio_setting.group_ratio" {
			oldBilling[key] = value
		}
		return nil
	}))
	t.Cleanup(func() { require.NoError(t, config.GlobalConfig.LoadFromDB(oldBilling)) })
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":           `{"wand-vega-video-1.0-pro":"per_duration"}`,
		"billing_setting.billing_duration_price": `{"wand-vega-video-1.0-pro":{"default":0.001,"1080p":0.002}}`,
		"group_ratio_setting.group_ratio":        `{"default":1}`,
	}))
	oldFactory := service.GetTaskAdaptorFunc
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(platform) }
	t.Cleanup(func() { service.GetTaskAdaptorFunc = oldFactory })
	user := model.User{Username: "vega-owner", Group: "default", Status: common.UserStatusEnabled, Quota: 100_000}
	require.NoError(t, model.DB.Create(&user).Error)
	project := model.BusinessProject{OwnerUserId: user.Id, CompanyId: 1, Status: model.BusinessProjectStatusEnabled, Name: "isolated"}
	require.NoError(t, model.DB.Create(&project).Error)
	for key, projectID := range map[string]int{"wandpersonal": 0, "wandproject": project.Id} {
		require.NoError(t, model.DB.Create(&model.Token{UserId: user.Id, ProjectId: projectID, Key: key,
			Status: common.TokenStatusEnabled, ExpiredTime: -1, UnlimitedQuota: true}).Error)
	}

	var calls, nonRealQueries, livenessQueries, submissions atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		assert.Equal(t, "Bearer tokenhub-original", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST " + constant.WandLivenessPath:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token_id":"verify-upstream","h5_link":"https://example.com/verify"}`))
		case "GET " + constant.WandLivenessPath + "/verify-upstream":
			if livenessQueries.Add(1) == 1 {
				_, _ = w.Write([]byte(`{"token_id":"verify-upstream","status":"WAIT"}`))
			} else {
				_, _ = w.Write([]byte(`{"token_id":"verify-upstream","status":"DONE","group_id":"real-upstream-group"}`))
			}
		case "POST " + constant.WandAssetsPath:
			var req dto.WandAssetRequest
			if !assert.NoError(t, common.DecodeJson(r.Body, &req)) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			assert.Empty(t, req.Model)
			w.WriteHeader(http.StatusCreated)
			if req.IsRealPerson != nil && *req.IsRealPerson {
				assert.Equal(t, "real-upstream-group", req.GroupID)
				_, _ = w.Write([]byte(`{"id":"asset-real","group_id":"real-upstream-group"}`))
			} else {
				assert.NotNil(t, req.IsRealPerson)
				assert.Empty(t, req.GroupID)
				_, _ = w.Write([]byte(`{"id":"asset-nonreal","group_id":"nonreal-upstream-group"}`))
			}
		case "GET " + constant.WandAssetsPath + "/asset-real":
			_, _ = w.Write([]byte(`{"id":"asset-real","status":"DONE","group_id":"real-upstream-group"}`))
		case "GET " + constant.WandAssetsPath + "/asset-nonreal":
			status := "WAIT"
			if nonRealQueries.Add(1) > 1 {
				status = "DONE"
			}
			_, _ = fmt.Fprintf(w, `{"id":"asset-nonreal","status":%q,"group_id":"nonreal-upstream-group"}`, status)
		case "POST " + constant.WandTasksPath:
			var req dto.WandVideoRequest
			if !assert.NoError(t, common.DecodeJson(r.Body, &req)) || !assert.Len(t, req.Content, 2) || !assert.NotNil(t, req.Content[1].ImageURL) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			assert.Equal(t, "reference_image", req.Content[1].Role)
			assert.Equal(t, "1080P", req.Resolution)
			if assert.NotNil(t, req.Duration) {
				assert.Equal(t, 5, *req.Duration)
			}
			index := submissions.Add(1)
			wantURL := "asset://asset-real"
			if index == 2 {
				wantURL = "asset://asset-nonreal"
			}
			assert.Equal(t, wantURL, req.Content[1].ImageURL.URL)
			w.WriteHeader(http.StatusCreated)
			_, _ = fmt.Fprintf(w, `{"id":"video-upstream-%d","status":"queued","model":%q}`, index, constant.WandDefaultModel)
		case "GET " + constant.WandTasksPath + "/video-upstream-1", "GET " + constant.WandTasksPath + "/video-upstream-2":
			id := strings.TrimPrefix(r.URL.Path, constant.WandTasksPath+"/")
			_, _ = fmt.Fprintf(w, `{"id":%q,"status":"succeeded","model":%q,"content":{"video_url":"https://example.com/result.mp4"}}`, id, constant.WandDefaultModel)
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)
	channel := model.Channel{Type: constant.ChannelTypeTencent, Name: "vega", BaseURL: &upstream.URL,
		Key: "tokenhub-original\ntokenhub-other", Group: "default", Models: constant.WandDefaultModel,
		ChannelInfo: model.ChannelInfo{IsMultiKey: true}}
	fixtureDB := model.DB.Session(&gorm.Session{SkipHooks: true})
	require.NoError(t, fixtureDB.Create(&channel).Error)
	require.NoError(t, channel.AddAbilities(fixtureDB))

	engine := gin.New()
	t.Setenv("FRONTEND_BASE_URL", "https://example.com/dashboard")
	SetRouter(engine, WebAssets{})
	request := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(recorder, r)
		require.Equal(t, status, recorder.Code, recorder.Body.String())
		return recorder
	}
	resource := func(method, path, body string, status int) dto.WandResourceResponse {
		t.Helper()
		w := request(method, path, "wandpersonal", body, status)
		var response dto.WandResourceResponse
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
		return response
	}
	nativeVideo := func(id string) string {
		return fmt.Sprintf(`{"model":%q,"duration":5,"resolution":"1080P","content":[{"type":"text","text":"Turn toward the camera"},{"type":"image_url","image_url":{"url":%q},"role":"reference_image"}]}`, constant.WandDefaultModel, "asset://"+id)
	}
	request(http.MethodPost, constant.WandLivenessPath, "", `{}`, http.StatusUnauthorized)
	request(http.MethodPost, constant.WandAssetsPath, "wandpersonal", `{"action":"create","url":"https://127.0.0.1/photo.jpg","asset_type":"Image"}`, http.StatusBadRequest)
	privateReference := strings.Replace(nativeVideo("placeholder"), "asset://placeholder", "https://127.0.0.1/photo.jpg", 1)
	request(http.MethodPost, constant.WandTasksPath, "wandpersonal", privateReference, http.StatusBadRequest)
	const mediaURL = "https://93.184.216.34/photo.jpg"
	const register = `{"action":"create","url":%q,"asset_type":"Image","is_real_person":%t,"group_id":%q}`
	request(http.MethodPost, constant.WandAssetsPath, "wandpersonal", fmt.Sprintf(register, mediaURL, true, ""), http.StatusBadRequest)
	assert.Zero(t, calls.Load())

	nonReal := resource(http.MethodPost, constant.WandAssetsPath, fmt.Sprintf(register, mediaURL, false, ""), http.StatusCreated)
	require.NotEmpty(t, nonReal.ID)
	assert.NotEqual(t, "asset-nonreal", nonReal.ID)
	assert.Equal(t, "WAIT", resource(http.MethodGet, constant.WandAssetsPath+"/"+nonReal.ID, "", http.StatusOK).Status)
	request(http.MethodPost, constant.WandTasksPath, "wandpersonal", nativeVideo(nonReal.ID), http.StatusConflict)
	request(http.MethodGet, constant.WandAssetsPath+"/"+nonReal.ID, "wandproject", "", http.StatusNotFound)
	request(http.MethodPost, constant.WandTasksPath, "wandproject", nativeVideo(nonReal.ID), http.StatusNotFound)
	assert.Equal(t, "DONE", resource(http.MethodGet, constant.WandAssetsPath+"/"+nonReal.ID, "", http.StatusOK).Status)

	verify := resource(http.MethodPost, constant.WandLivenessPath, `{}`, http.StatusCreated)
	assert.NotEqual(t, "verify-upstream", verify.TokenID)
	assert.Equal(t, "https://example.com/verify", verify.H5Link)
	// Once the unbound selector would choose another key, all existing resources
	// and their tasks must still use the original key.
	require.NoError(t, fixtureDB.Model(&model.Channel{}).Where("id = ?", channel.Id).UpdateColumn("key", "tokenhub-other\ntokenhub-original").Error)
	otherChannel := model.Channel{Type: constant.ChannelTypeTencent, Name: "other", BaseURL: &upstream.URL,
		Key: "other-channel", Group: "default", Models: constant.WandDefaultModel, Priority: common.GetPointer(int64(100))}
	require.NoError(t, fixtureDB.Create(&otherChannel).Error)
	require.NoError(t, otherChannel.AddAbilities(fixtureDB))
	pending := resource(http.MethodGet, constant.WandLivenessPath+"/"+verify.TokenID, "", http.StatusOK)
	assert.Equal(t, "WAIT", pending.Status)
	assert.Empty(t, pending.GroupID)
	verified := resource(http.MethodGet, constant.WandLivenessPath+"/"+verify.TokenID, "", http.StatusOK)
	require.Equal(t, "DONE", verified.Status)
	require.NotEmpty(t, verified.GroupID)
	assert.NotEqual(t, "real-upstream-group", verified.GroupID)
	for range common.CriticalRateLimitNum + 1 {
		assert.Equal(t, verified.GroupID, resource(http.MethodGet, constant.WandLivenessPath+"/"+verify.TokenID, "", http.StatusOK).GroupID)
	}
	request(http.MethodPost, constant.WandAssetsPath, "wandproject", fmt.Sprintf(register, mediaURL, true, verified.GroupID), http.StatusNotFound)
	real := resource(http.MethodPost, constant.WandAssetsPath, fmt.Sprintf(register, mediaURL, true, verified.GroupID), http.StatusCreated)
	assert.Equal(t, verified.GroupID, real.GroupID)
	assert.Equal(t, "DONE", resource(http.MethodGet, constant.WandAssetsPath+"/"+real.ID, "", http.StatusOK).Status)

	w := request(http.MethodPost, constant.WandTasksPath, "wandpersonal", nativeVideo(real.ID), http.StatusCreated)
	var taskResponse dto.WandVideoResult
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &taskResponse))
	require.NotEmpty(t, taskResponse.ID)
	assert.Equal(t, "queued", taskResponse.Status)
	request(http.MethodGet, constant.WandTasksPath+"/"+taskResponse.ID, "wandproject", "", http.StatusNotFound)
	assert.Equal(t, 1, service.RunTaskPollingOnce(t.Context(), nil).UnfinishedTasks)
	w = request(http.MethodGet, constant.WandTasksPath+"/"+taskResponse.ID, "wandpersonal", "", http.StatusOK)
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &taskResponse))
	assert.Equal(t, "succeeded", taskResponse.Status)
	require.NotNil(t, taskResponse.Content)
	assert.Equal(t, "https://example.com/result.mp4", taskResponse.Content.VideoURL)
	request(http.MethodGet, "/v1/videos/"+taskResponse.ID+"/content", "wandproject", "", http.StatusNotFound)
	request(http.MethodGet, "/suno/fetch/"+taskResponse.ID, "wandproject", "", http.StatusBadRequest)
	w = request(http.MethodPost, "/suno/fetch", "wandproject", fmt.Sprintf(`{"ids":[%q]}`, taskResponse.ID), http.StatusOK)
	assert.NotContains(t, w.Body.String(), taskResponse.ID)

	generic := fmt.Sprintf(`{"model":%q,"prompt":"Turn toward the camera","duration":5,"metadata":{"references":[{"asset_id":%q,"role":"reference_image"}]}}`, constant.WandDefaultModel, nonReal.ID)
	w = request(http.MethodPost, "/v1/videos", "wandpersonal", generic, http.StatusOK)
	var genericResponse struct {
		ID string `json:"id"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &genericResponse))
	genericTask, exists, err := model.GetByTaskId(user.Id, genericResponse.ID)
	require.NoError(t, err)
	require.True(t, exists)
	assert.Equal(t, common.QuotaFromFloat(0.002*5*common.QuotaPerUnit), genericTask.Quota)
	assert.EqualValues(t, 2, submissions.Load())
	assert.Equal(t, 1, service.RunTaskPollingOnce(t.Context(), nil).UnfinishedTasks)
	w = request(http.MethodGet, "/v1/videos/"+genericTask.TaskID, "wandpersonal", "", http.StatusOK)
	assert.Contains(t, w.Body.String(), "https://example.com/result.mp4")
}
