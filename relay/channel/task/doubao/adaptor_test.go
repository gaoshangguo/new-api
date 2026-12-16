package doubao

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConvertToRequestPayloadForwardsDurationAndResolution(t *testing.T) {
	tests := []struct {
		name           string
		req            relaycommon.TaskSubmitReq
		wantDuration   int
		wantResolution string
	}{
		{
			name:           "top-level duration is forwarded",
			req:            relaycommon.TaskSubmitReq{Model: "happywan", Prompt: "p", Duration: 10},
			wantDuration:   10,
			wantResolution: "720p",
		},
		{
			name:           "top-level seconds is forwarded",
			req:            relaycommon.TaskSubmitReq{Model: "happywan", Prompt: "p", Seconds: "15"},
			wantDuration:   15,
			wantResolution: "720p",
		},
		{
			name: "metadata duration is forwarded",
			req: relaycommon.TaskSubmitReq{
				Model:    "happywan",
				Prompt:   "p",
				Metadata: map[string]interface{}{"duration": float64(7)},
			},
			wantDuration:   7,
			wantResolution: "720p",
		},
		{
			name: "metadata duration is clamped",
			req: relaycommon.TaskSubmitReq{
				Model:    "happywan",
				Prompt:   "p",
				Metadata: map[string]interface{}{"duration": float64(99999)},
			},
			wantDuration:   relaycommon.MaxTaskDurationSeconds,
			wantResolution: "720p",
		},
		{
			name: "explicit resolution is preserved",
			req: relaycommon.TaskSubmitReq{
				Model:    "happywan",
				Prompt:   "p",
				Metadata: map[string]interface{}{"resolution": "1080p"},
			},
			wantResolution: "1080p",
		},
		{
			name: "draft defaults to 480p",
			req: relaycommon.TaskSubmitReq{
				Model:    "seedance-2.5",
				Prompt:   "p",
				Metadata: map[string]interface{}{"draft": true},
			},
			wantResolution: "480p",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload, err := (&TaskAdaptor{}).convertToRequestPayload(&tt.req)
			require.NoError(t, err)
			if tt.wantDuration == 0 {
				assert.Nil(t, payload.Duration)
			} else {
				require.NotNil(t, payload.Duration)
				assert.Equal(t, dto.IntValue(tt.wantDuration), *payload.Duration)
			}
			assert.Equal(t, tt.wantResolution, payload.Resolution)
		})
	}
}

func TestEstimateBillingUsesMetadataDurationAndDefaultResolution(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"happywan-test":"per_duration"}`,
		"billing_setting.billing_duration_price": `{"happywan-test":{
			"default":0.0410958904,
			"720p":0.0821917808,
			"1080p":0.1643835616
		}}`,
	}))

	estimate := func(t *testing.T, req relaycommon.TaskSubmitReq) map[string]float64 {
		t.Helper()
		gin.SetMode(gin.TestMode)
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Set("task_request", req)
		info := &relaycommon.RelayInfo{OriginModelName: "happywan-test"}
		return (&TaskAdaptor{}).EstimateBilling(c, info)
	}

	t.Run("missing resolution defaults to 720p", func(t *testing.T) {
		ratios := estimate(t, relaycommon.TaskSubmitReq{Duration: 10})
		require.NotNil(t, ratios)
		assert.InDelta(t, 2.0, ratios["resolution"], 1e-9)
		assert.Equal(t, float64(10), ratios["seconds"])
	})

	t.Run("explicit 1080p uses its tier ratio", func(t *testing.T) {
		ratios := estimate(t, relaycommon.TaskSubmitReq{
			Duration: 5,
			Metadata: map[string]interface{}{"resolution": "1080p"},
		})
		require.NotNil(t, ratios)
		assert.InDelta(t, 4.0, ratios["resolution"], 1e-9)
		assert.Equal(t, float64(5), ratios["seconds"])
	})

	t.Run("metadata duration is used for billing", func(t *testing.T) {
		ratios := estimate(t, relaycommon.TaskSubmitReq{
			Metadata: map[string]interface{}{"duration": float64(12)},
		})
		require.NotNil(t, ratios)
		assert.Equal(t, float64(12), ratios["seconds"])
	})

	t.Run("metadata duration is clamped", func(t *testing.T) {
		ratios := estimate(t, relaycommon.TaskSubmitReq{
			Metadata: map[string]interface{}{"duration": "99999"},
		})
		require.NotNil(t, ratios)
		assert.Equal(t, float64(relaycommon.MaxTaskDurationSeconds), ratios["seconds"])
	})
}

func TestBuildRequestHeaderSetsIdempotencyKey(t *testing.T) {
	adaptor := &TaskAdaptor{apiKey: "sk-test"}

	req, err := http.NewRequest(http.MethodPost, "https://example.com", nil)
	require.NoError(t, err)
	require.NoError(t, adaptor.BuildRequestHeader(nil, req, &relaycommon.RelayInfo{
		TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_abc"},
	}))
	assert.Equal(t, "Bearer sk-test", req.Header.Get("Authorization"))
	assert.Equal(t, "task_abc", req.Header.Get("Idempotency-Key"))

	req, err = http.NewRequest(http.MethodPost, "https://example.com", nil)
	require.NoError(t, err)
	require.NoError(t, adaptor.BuildRequestHeader(nil, req, &relaycommon.RelayInfo{
		TaskRelayInfo: &relaycommon.TaskRelayInfo{},
	}))
	assert.Empty(t, req.Header.Get("Idempotency-Key"))
}

func TestParseTaskResultStatusMapping(t *testing.T) {
	tests := []struct {
		status     string
		wantStatus string
		wantReason string
	}{
		{"pending", string(model.TaskStatusQueued), ""},
		{"queued", string(model.TaskStatusQueued), ""},
		{"processing", string(model.TaskStatusInProgress), ""},
		{"running", string(model.TaskStatusInProgress), ""},
		{"succeeded", string(model.TaskStatusSuccess), ""},
		{"failed", string(model.TaskStatusFailure), "upstream failed"},
		{"cancelled", string(model.TaskStatusFailure), "task cancelled"},
		{"expired", string(model.TaskStatusFailure), "expired"},
	}
	for _, tt := range tests {
		t.Run(tt.status, func(t *testing.T) {
			body := `{"id":"t1","status":"` + tt.status + `"}`
			if tt.status == "failed" {
				body = `{"id":"t1","status":"failed","error":{"code":"internal_error","message":"upstream failed"}}`
			}
			info, err := (&TaskAdaptor{}).ParseTaskResult([]byte(body))
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, info.Status)
			assert.Equal(t, tt.wantReason, info.Reason)
		})
	}
}
