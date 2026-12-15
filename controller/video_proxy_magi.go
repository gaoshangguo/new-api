package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

// magiQueryPath 是 magi 任务查询路径后缀，与 magi 适配器的 submitPath 保持一致。
const magiQueryPath = "/doubao/contents/generations/tasks/"

// refreshMagiVideoURL 重新查询上游任务，返回最新的签名视频链接。
//
// magi-2 的 content.video_url 是 1 小时有效的签名链接，过期后必须重新查询。
// 上游查询接口只需要 Bearer 认证头。返回空字符串且无错误表示任务尚未成功或
// 上游没有返回链接；调用方应回退到任务快照里的旧链接。
func refreshMagiVideoURL(ctx context.Context, channel *model.Channel, task *model.Task, proxy string) (string, error) {
	if channel == nil || task == nil {
		return "", fmt.Errorf("channel or task is nil")
	}

	baseURL := strings.TrimRight(channel.GetBaseURL(), "/")
	if baseURL == "" {
		return "", fmt.Errorf("channel base URL is empty")
	}
	upstreamTaskID := strings.TrimSpace(task.GetUpstreamTaskID())
	if upstreamTaskID == "" {
		return "", fmt.Errorf("upstream task id is empty")
	}

	apiKey := channel.Key
	if apiKey == "" {
		return "", fmt.Errorf("channel key is empty")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(queryCtx, http.MethodGet, baseURL+magiQueryPath+upstreamTaskID, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return "", fmt.Errorf("new proxy http client failed: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// 读取有限字节便于日志排查，不返回给客户端。
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("upstream returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var result struct {
		Status  string `json:"status"`
		Content struct {
			VideoURL string `json:"video_url"`
		} `json:"content"`
	}
	if err := common.DecodeJson(io.LimitReader(resp.Body, 64*1024), &result); err != nil {
		return "", fmt.Errorf("decode magi task response failed: %w", err)
	}
	if result.Status != "succeeded" {
		return "", nil
	}
	return strings.TrimSpace(result.Content.VideoURL), nil
}
