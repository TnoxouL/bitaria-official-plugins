package catalog

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"bitaria/ncm-bridge/internal/contract"
	"bitaria/ncm-bridge/internal/rpc"
)

type cloudUploadParams struct {
	FilePath string `json:"file_path"`
	Title    string `json:"title,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Album    string `json:"album,omitempty"`
}

func (s *Service) handleCloudUpload(ctx context.Context, raw json.RawMessage) (any, error) {
	var p cloudUploadParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "invalid cloud upload params")
	}
	filePath := strings.TrimSpace(p.FilePath)
	if filePath == "" {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "file_path is required")
	}
	up, ok := s.upstream.(*defaultNeteaseUpstream)
	if !ok {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "cloud upload requires netease upstream")
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, fmt.Sprintf("read file failed: %v", err))
	}
	if len(data) == 0 {
		return nil, rpc.NewError(contract.ErrCodeInvalidParams, "audio file is empty")
	}

	sum := md5.Sum(data)
	md5Hex := hex.EncodeToString(sum[:])
	baseName := filepath.Base(filePath)
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(baseName)), ".")
	if ext == "" {
		ext = "flac"
	}
	stem := strings.TrimSuffix(baseName, filepath.Ext(baseName))

	title := strings.TrimSpace(p.Title)
	artist := strings.TrimSpace(p.Artist)
	album := strings.TrimSpace(p.Album)
	if title == "" {
		if parts := strings.SplitN(stem, " - ", 2); len(parts) == 2 {
			if artist == "" {
				artist = strings.TrimSpace(parts[0])
			}
			title = strings.TrimSpace(parts[1])
		} else {
			title = stem
		}
	}
	if artist == "" {
		artist = "未知歌手"
	}
	if album == "" {
		album = "未知专辑"
	}

	checkBody, err := up.postWeapi(ctx, defaultMainOrigin, "/weapi/cloud/upload/check", map[string]string{
		"bitrate": "999000",
		"ext":     "",
		"length":  strconv.Itoa(len(data)),
		"md5":     md5Hex,
		"songId":  "0",
		"version": "1",
	}, nil)
	if err != nil {
		return nil, err
	}

	var checkResp struct {
		NeedUpload bool   `json:"needUpload"`
		SongID     string `json:"songId"`
	}
	_ = json.Unmarshal(checkBody, &checkResp)
	songID := checkResp.SongID
	if songID == "" {
		songID = "0"
	}

	tokenBody, err := up.postWeapi(ctx, defaultMainOrigin, "/weapi/nos/token/alloc", map[string]string{
		"bucket":      "",
		"ext":         ext,
		"filename":    stem,
		"local":       "false",
		"nos_product": "3",
		"type":        "audio",
		"md5":         md5Hex,
	}, nil)
	if err != nil {
		return nil, err
	}

	var tokenResp struct {
		Result struct {
			Token      string `json:"token"`
			ObjectKey  string `json:"objectKey"`
			ResourceID int64  `json:"resourceId"`
		} `json:"result"`
	}
	if err := json.Unmarshal(tokenBody, &tokenResp); err != nil || tokenResp.Result.Token == "" {
		return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, "failed allocating cloud upload token")
	}

	if checkResp.NeedUpload {
		objKey := strings.ReplaceAll(url.PathEscape(tokenResp.Result.ObjectKey), "%2F", "/")
		uploadURL := fmt.Sprintf("https://ymusic.nosdn.127.net/%s?offset=0&complete=true&version=1.0", objKey)
		req, reqErr := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, bytes.NewReader(data))
		if reqErr != nil {
			return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, reqErr.Error())
		}
		req.Header.Set("x-nos-token", tokenResp.Result.Token)
		req.Header.Set("Content-MD5", md5Hex)
		req.Header.Set("Content-Type", "audio/mpeg")
		resp, doErr := up.client.Do(req)
		if doErr != nil {
			return nil, rpc.NewError(contract.ErrCodeUpstreamInvalidResponse, fmt.Sprintf("nos upload failed: %v", doErr))
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, rpc.NewError(
				contract.ErrCodeUpstreamInvalidResponse,
				fmt.Sprintf("nos upload returned status %d", resp.StatusCode),
			)
		}
	}

	infoBody, err := up.postWeapi(ctx, defaultMainOrigin, "/weapi/upload/cloud/info/v2", map[string]string{
		"md5":        md5Hex,
		"songid":     songID,
		"filename":   baseName,
		"song":       title,
		"album":      album,
		"artist":     artist,
		"bitrate":    "999000",
		"resourceId": strconv.FormatInt(tokenResp.Result.ResourceID, 10),
	}, nil)
	if err != nil {
		return nil, err
	}

	var infoResp struct {
		SongID string `json:"songId"`
	}
	_ = json.Unmarshal(infoBody, &infoResp)
	pubID := infoResp.SongID
	if pubID == "" {
		pubID = songID
	}

	_, err = up.postWeapi(ctx, defaultMainOrigin, "/weapi/cloud/pub/v2", map[string]string{
		"songid": pubID,
	}, nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"ok":            true,
		"song_id":       pubID,
		"title":         title,
		"artist":        artist,
		"instant_match": !checkResp.NeedUpload,
	}, nil
}
