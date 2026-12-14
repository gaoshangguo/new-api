package helper

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelPriceHelperTieredUsesPreloadedRequestInput(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"tiered-test-model":"tiered_expr"}`,
		"billing_setting.billing_expr": `{"tiered-test-model":"param(\"stream\") == true ? tier(\"stream\", p * 3) : tier(\"base\", p * 2)"}`,
	}))

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	req := httptest.NewRequest(http.MethodPost, "/api/channel/test/1", nil)
	req.Body = nil
	req.ContentLength = 0
	req.Header.Set("Content-Type", "application/json")
	ctx.Request = req
	ctx.Set("group", "default")

	info := &relaycommon.RelayInfo{
		OriginModelName: "tiered-test-model",
		UserGroup:       "default",
		UsingGroup:      "default",
		RequestHeaders:  map[string]string{"Content-Type": "application/json"},
		BillingRequestInput: &billingexpr.RequestInput{
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    []byte(`{"stream":true}`),
		},
	}

	priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{
		BillingRatios: map[string]float64{"n": 3},
	})
	require.NoError(t, err)
	require.Equal(t, 1500, priceData.QuotaToPreConsume)
	require.NotNil(t, info.TieredBillingSnapshot)
	require.Equal(t, "stream", info.TieredBillingSnapshot.EstimatedTier)
	require.Equal(t, billing_setting.BillingModeTieredExpr, info.TieredBillingSnapshot.BillingMode)
	require.Equal(t, common.QuotaPerUnit, info.TieredBillingSnapshot.QuotaPerUnit)
}

func TestModelPriceHelperTieredPreConsumeMaxTokensFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"tiered-fallback-model":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"tiered-fallback-model":"tier(\"base\", p * 3 + c * 15)"}`,
		"group_ratio_setting.group_ratio": `{"default":1,"free":0}`,
	}))

	const promptTokens = 1000

	cases := []struct {
		name      string
		group     string
		maxTokens int
		expected  int
	}{
		{
			// max_tokens omitted in a paid group -> fall back to 8192 completion tokens.
			// p*3 + c*15 = 1000*3 + 8192*15 = 125880 -> /1e6 * 500000 = 62940
			name:      "non-free group falls back to 8192 completion tokens",
			group:     "default",
			maxTokens: 0,
			expected:  62940,
		},
		{
			// explicit max_tokens is used verbatim, no fallback.
			// 1000*3 + 100*15 = 4500 -> /1e6 * 500000 = 2250
			name:      "explicit max_tokens is used verbatim",
			group:     "default",
			maxTokens: 100,
			expected:  2250,
		},
		{
			// free group (ratio 0) stays zero; fallback is gated on non-zero group ratio.
			name:      "free group stays zero without fallback",
			group:     "free",
			maxTokens: 0,
			expected:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			req.Header.Set("Content-Type", "application/json")
			ctx.Request = req
			ctx.Set("group", tc.group)

			info := &relaycommon.RelayInfo{
				OriginModelName: "tiered-fallback-model",
				UserGroup:       tc.group,
				UsingGroup:      tc.group,
				RequestHeaders:  map[string]string{"Content-Type": "application/json"},
				BillingRequestInput: &billingexpr.RequestInput{
					Headers: map[string]string{"Content-Type": "application/json"},
					Body:    []byte(`{}`),
				},
			}

			priceData, err := ModelPriceHelper(ctx, info, promptTokens, &types.TokenCountMeta{MaxTokens: tc.maxTokens})
			require.NoError(t, err)
			require.Equal(t, tc.expected, priceData.QuotaToPreConsume)
		})
	}
}

func TestModelPriceHelperTieredRejectsPreConsumeOverflow(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"tiered-overflow-model":"tiered_expr"}`,
		"billing_setting.billing_expr":    `{"tiered-overflow-model":"tier(\"overflow\", p * 1000000000000000)"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Set("group", "default")
	info := &relaycommon.RelayInfo{
		OriginModelName: "tiered-overflow-model",
		UserGroup:       "default",
		UsingGroup:      "default",
		BillingRequestInput: &billingexpr.RequestInput{
			Body: []byte(`{}`),
		},
	}

	_, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})

	var clamp *common.QuotaClamp
	require.ErrorAs(t, err, &clamp)
	require.Equal(t, "QuotaRound", clamp.Op)
	require.Equal(t, common.QuotaClampOverflow, clamp.Kind)
}

func TestHandleGroupRatioUserModelOverridePriority(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"group_ratio_setting.group_ratio":             `{"default":1,"vip":0.8}`,
		"group_ratio_setting.group_group_ratio":       `{"default":{"vip":0.7}}`,
		"user_model_ratio_setting.user_model_ratio":   `{"100":{"gpt-4o":0.5}}`,
		"quota_setting.enable_free_model_pre_consume": "false",
	}))

	cases := []struct {
		name         string
		userId       int
		model        string
		userGroup    string
		usingGroup   string
		autoGroup    string
		expected     float64
		hasUserModel bool
	}{
		{
			name:         "user model override wins over group special ratio",
			userId:       100,
			model:        "gpt-4o",
			userGroup:    "default",
			usingGroup:   "vip",
			expected:     0.5,
			hasUserModel: true,
		},
		{
			name:         "group special ratio wins when no user override",
			userId:       101,
			model:        "gpt-4o",
			userGroup:    "default",
			usingGroup:   "vip",
			expected:     0.7,
			hasUserModel: false,
		},
		{
			name:         "plain group ratio when nothing overrides",
			userId:       101,
			model:        "gpt-4o",
			userGroup:    "default",
			usingGroup:   "default",
			expected:     1,
			hasUserModel: false,
		},
		{
			name:         "user model override wins over auto_group",
			userId:       100,
			model:        "gpt-4o",
			userGroup:    "default",
			usingGroup:   "default",
			autoGroup:    "vip",
			expected:     0.5,
			hasUserModel: true,
		},
		{
			name:         "other models fall back to group resolution",
			userId:       100,
			model:        "claude-3-5-sonnet",
			userGroup:    "default",
			usingGroup:   "default",
			expected:     1,
			hasUserModel: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			if tc.autoGroup != "" {
				ctx.Set("auto_group", tc.autoGroup)
			}

			info := &relaycommon.RelayInfo{
				UserId:          tc.userId,
				OriginModelName: tc.model,
				UserGroup:       tc.userGroup,
				UsingGroup:      tc.usingGroup,
			}

			result := HandleGroupRatio(ctx, info)
			require.Equal(t, tc.expected, result.GroupRatio)
			require.Equal(t, tc.hasUserModel, result.HasUserModelRatio)
		})
	}
}

func TestModelPriceHelperUserModelRatioOverrideBilling(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	savedModelRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedModelRatios))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"user_model_ratio_setting.user_model_ratio":   `{"100":{"gpt-4o":0.5},"102":{"gpt-4o":0}}`,
		"group_ratio_setting.group_ratio":             `{"default":1}`,
		"quota_setting.enable_free_model_pre_consume": "false",
	}))
	modelRatios, err := common.Marshal(map[string]float64{"gpt-4o": 30})
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(modelRatios)))

	cases := []struct {
		name          string
		userId        int
		expectedQuota int
		expectFree    bool
	}{
		{
			name:          "discounted user pre-consumes at override ratio",
			userId:        100,
			expectedQuota: 15000, // 1000 * 30 * 0.5
		},
		{
			name:          "zero override ratio pre-consumes nothing",
			userId:        102,
			expectedQuota: 0,
			expectFree:    true,
		},
		{
			name:          "no override falls back to group ratio",
			userId:        101,
			expectedQuota: 30000, // 1000 * 30 * 1
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			ctx.Set("group", "default")

			info := &relaycommon.RelayInfo{
				UserId:          tc.userId,
				OriginModelName: "gpt-4o",
				UserGroup:       "default",
				UsingGroup:      "default",
			}

			priceData, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
			require.NoError(t, err)
			require.Equal(t, tc.expectedQuota, priceData.QuotaToPreConsume)
			require.Equal(t, tc.expectFree, priceData.FreeModel)
		})
	}
}

func TestModelPriceHelperRequestBillingRatiosOnlyApplyToFixedPrice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	savedModelPrices := ratio_setting.ModelPrice2JSONString()
	savedModelRatios := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(savedModelPrices))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(savedModelRatios))
	})

	modelPrices, err := common.Marshal(map[string]float64{
		"fixed-image-price":      0.04,
		"fractional-image-price": 0.0000012,
		"overflow-image-price":   float64(common.MaxQuota) / common.QuotaPerUnit / 2,
	})
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(string(modelPrices)))
	modelRatios, err := common.Marshal(map[string]float64{"ratio-image-price": 15})
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(string(modelRatios)))

	tests := []struct {
		name           string
		model          string
		wantQuota      int
		wantUsePrice   bool
		wantImageCount bool
	}{
		{
			name:           "fixed price applies image count",
			model:          "fixed-image-price",
			wantQuota:      180000,
			wantUsePrice:   true,
			wantImageCount: true,
		},
		{
			name:         "ratio price ignores request billing ratios",
			model:        "ratio-image-price",
			wantQuota:    15000,
			wantUsePrice: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Set("group", "default")
			info := &relaycommon.RelayInfo{
				OriginModelName: tt.model,
				UserGroup:       "default",
				UsingGroup:      "default",
			}
			meta := &types.TokenCountMeta{
				ImagePriceRatio: 3,
				BillingRatios:   map[string]float64{"n": 3},
			}

			priceData, err := ModelPriceHelper(ctx, info, 1000, meta)

			require.NoError(t, err)
			require.Equal(t, tt.wantQuota, priceData.QuotaToPreConsume)
			require.Equal(t, tt.wantUsePrice, priceData.UsePrice)
			require.Equal(t, tt.wantImageCount, priceData.HasOtherRatio("n"))
			require.Equal(t, priceData.OtherRatios(), info.PriceData.OtherRatios())
		})
	}

	newInfo := func(model string) (*gin.Context, *relaycommon.RelayInfo) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		return ctx, &relaycommon.RelayInfo{
			OriginModelName: model,
			UserGroup:       "default",
			UsingGroup:      "default",
		}
	}
	meta := &types.TokenCountMeta{BillingRatios: map[string]float64{"n": 3}}

	ctx, info := newInfo("fractional-image-price")
	priceData, err := ModelPriceHelper(ctx, info, 0, meta)
	require.NoError(t, err)
	// 0.0000012 * 500000 * 3 = 1.8, then truncate once to 1.
	require.Equal(t, 1, priceData.QuotaToPreConsume)

	ctx, info = newInfo("overflow-image-price")
	_, err = ModelPriceHelper(ctx, info, 0, meta)
	var clamp *common.QuotaClamp
	require.ErrorAs(t, err, &clamp)
	require.Equal(t, "QuotaFromFloat", clamp.Op)
	require.Equal(t, common.QuotaClampOverflow, clamp.Kind)
	require.Nil(t, info.Billing)
}

func TestModelPriceHelperPerCallVideoToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":        `{"video-token-model":"video_token","video-token-unpriced":"video_token"}`,
		"billing_setting.billing_token_price": `{"video-token-model":{"720p":1.2,"1080p":1.8}}`,
		"group_ratio_setting.group_ratio":     `{"default":1,"free":0}`,
	}))

	newInfo := func(group, resolution string) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			OriginModelName: "video-token-model",
			UserId:          1,
			UserGroup:       group,
			UsingGroup:      group,
			VideoBillingSpec: &relaycommon.VideoBillingSpec{
				Resolution:      resolution,
				Width:           1920,
				Height:          1080,
				FPS:             24,
				Seconds:         5,
				EstimatedTokens: 243000,
			},
		}
	}

	t.Run("1080p uses its own per-token price", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := newInfo("default", "1080p")

		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		// 243000 / 1e6 * 1.8 * 500000 = 218700
		require.Equal(t, 218700, priceData.Quota)
		require.Equal(t, 218700, priceData.QuotaToPreConsume)
		require.False(t, priceData.UsePrice)
		require.Equal(t, 1.8, info.VideoBillingSpec.TokenPrice)
		require.Equal(t, "1080p", info.VideoBillingSpec.Resolution)
	})

	t.Run("unknown resolution falls back to the configured fallback tier", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := newInfo("default", "1440p")

		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		// 无 default 档时取已配置档位的最小值 720p：243000 / 1e6 * 1.2 * 500000 = 145800
		require.Equal(t, 145800, priceData.Quota)
		require.Equal(t, "720p", info.VideoBillingSpec.Resolution)
		require.Equal(t, 1.2, info.VideoBillingSpec.TokenPrice)
	})

	t.Run("free group is charged nothing", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "free")
		info := newInfo("free", "1080p")

		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		require.Equal(t, 0, priceData.Quota)
	})

	t.Run("missing spec is rejected", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := &relaycommon.RelayInfo{
			OriginModelName: "video-token-model",
			UserId:          1,
			UserGroup:       "default",
			UsingGroup:      "default",
		}

		_, err := ModelPriceHelperPerCall(ctx, info)
		require.Error(t, err)
	})

	require.True(t, HasModelBillingConfig("video-token-model"))
	require.False(t, HasModelBillingConfig("video-token-unpriced"))
}

// TestModelPriceHelperPerCallPerDurationRefVideoPrice 覆盖按时长计费的参考视频变体：
// 基准价按变体解析，且 基准价 × 分辨率倍率 的乘积等于该档位的实际单价。
func TestModelPriceHelperPerCallPerDurationRefVideoPrice(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":               `{"duration-ref-model":"per_duration"}`,
		"billing_setting.billing_duration_price":     `{"duration-ref-model":{"default":0.04,"720p":0.02,"1080p":0.06}}`,
		"billing_setting.billing_duration_price_ref": `{"duration-ref-model":{"default":0.03,"1080p":0.045}}`,
		"group_ratio_setting.group_ratio":            `{"default":1}`,
	}))

	baseQuota := func(t *testing.T, hasRef bool) int {
		t.Helper()
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := &relaycommon.RelayInfo{
			OriginModelName:   "duration-ref-model",
			UserId:            1,
			UserGroup:         "default",
			UsingGroup:        "default",
			HasReferenceVideo: hasRef,
		}
		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		require.True(t, priceData.UsePrice)
		return priceData.Quota
	}

	t.Run("reference video request uses the reference base price", func(t *testing.T) {
		// 0.03 美元/秒 × 500000
		require.Equal(t, 15000, baseQuota(t, true))
	})

	t.Run("request without reference video uses the base price", func(t *testing.T) {
		// 0.04 美元/秒 × 500000
		require.Equal(t, 20000, baseQuota(t, false))
	})

	t.Run("base price times resolution ratio equals the tier price", func(t *testing.T) {
		// 参考视频 1080p：0.03 × (0.045/0.03) = 0.045 美元/秒
		ratio, ok := billing_setting.GetBillingDurationResolutionRatio("duration-ref-model", "1080p", true)
		require.True(t, ok)
		require.InDelta(t, 0.045, 0.03*ratio, 1e-9)

		// 参考视频表未配置 720p，回落基础表 0.02 美元/秒
		ratio, ok = billing_setting.GetBillingDurationResolutionRatio("duration-ref-model", "720p", true)
		require.True(t, ok)
		require.InDelta(t, 0.02, 0.03*ratio, 1e-9)

		// 无参考视频 1080p：0.04 × (0.06/0.04) = 0.06 美元/秒
		ratio, ok = billing_setting.GetBillingDurationResolutionRatio("duration-ref-model", "1080p", false)
		require.True(t, ok)
		require.InDelta(t, 0.06, 0.04*ratio, 1e-9)
	})
}

// TestModelPriceHelperVideoTokenRefVideoPrice 覆盖参考视频输入切换到差异价格表，
// 以及参考视频表未覆盖档位时回落到基础表。
func TestModelPriceHelperVideoTokenRefVideoPrice(t *testing.T) {
	gin.SetMode(gin.TestMode)

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})

	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":            `{"video-ref-model":"video_token"}`,
		"billing_setting.billing_token_price":     `{"video-ref-model":{"720p":1.2,"1080p":1.8}}`,
		"billing_setting.billing_token_price_ref": `{"video-ref-model":{"1080p":1.4}}`,
		"group_ratio_setting.group_ratio":         `{"default":1}`,
	}))

	newInfo := func(hasRef bool, resolution string) *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{
			OriginModelName:   "video-ref-model",
			UserId:            1,
			UserGroup:         "default",
			UsingGroup:        "default",
			HasReferenceVideo: hasRef,
			VideoBillingSpec: &relaycommon.VideoBillingSpec{
				Resolution:        resolution,
				Width:             1920,
				Height:            1080,
				FPS:               24,
				Seconds:           5,
				EstimatedTokens:   243000,
				HasReferenceVideo: hasRef,
			},
		}
	}

	t.Run("reference video input uses its own price", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := newInfo(true, "1080p")

		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		// 243000 / 1e6 * 1.4 * 500000 = 170100
		require.Equal(t, 170100, priceData.Quota)
		require.Equal(t, 1.4, info.VideoBillingSpec.TokenPrice)
	})

	t.Run("tier missing from the reference table falls back to the base table", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := newInfo(true, "720p")

		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		// 243000 / 1e6 * 1.2 * 500000 = 145800
		require.Equal(t, 145800, priceData.Quota)
		require.Equal(t, 1.2, info.VideoBillingSpec.TokenPrice)
	})

	t.Run("request without reference video keeps the base price", func(t *testing.T) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Set("group", "default")
		info := newInfo(false, "1080p")

		priceData, err := ModelPriceHelperPerCall(ctx, info)
		require.NoError(t, err)
		// 243000 / 1e6 * 1.8 * 500000 = 218700
		require.Equal(t, 218700, priceData.Quota)
		require.Equal(t, 1.8, info.VideoBillingSpec.TokenPrice)
	})

	t.Run("a model priced only for reference video requests is still listed as priced", func(t *testing.T) {
		saved := map[string]string{}
		require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
			saved[key] = value
			return nil
		}))
		t.Cleanup(func() {
			require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		})
		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
			"billing_setting.billing_mode":            `{"video-ref-only":"video_token"}`,
			"billing_setting.billing_token_price":     `{}`,
			"billing_setting.billing_token_price_ref": `{"video-ref-only":{"1080p":1.4}}`,
		}))

		require.True(t, HasModelBillingConfig("video-ref-only"))

		// 普通请求没有可用价格：参考视频价不得套用到无参考视频的请求上。
		_, _, ok := billing_setting.GetBillingTokenPrice("video-ref-only", "1080p", false)
		require.False(t, ok)
		price, _, ok := billing_setting.GetBillingTokenPrice("video-ref-only", "1080p", true)
		require.True(t, ok)
		require.Equal(t, 1.4, price)
	})
}
