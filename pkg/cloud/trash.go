package cloud

// Recycle-bin request formats are adapted from the OpenList drivers' Remove
// implementations (AGPL-3.0, see THIRD_PARTY.md): 115 web (via SheltonZhu/
// 115driver rb/delete), aliyundrive_open (openFile/recyclebin/trash), quark_uc
// (file/delete) and 139 (recyclebin/batchTrash and the legacy personal-cloud
// batch task). Only the recycle-bin variants are used; permanent-delete
// endpoints are deliberately absent from this file.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

// Trash moves one cloud file to its provider's recycle bin.
func (p *Providers) Trash(ctx context.Context, m Media) error {
	if m.RemoteID == "" {
		return errors.New("媒体缺少云端文件标识，无法移入回收站")
	}
	return p.With(ctx, m.Account, func(a *Account) error {
		switch a.Provider {
		case "115":
			return p.trash115(ctx, a, m.RemoteID)
		case "ali":
			return p.trashAli(ctx, a, m.RemoteID)
		case "quark":
			_, err := p.QuarkDo(ctx, a, "POST", "/file/delete", Object{"action_type": 1, "exclude_fids": []string{}, "filelist": []string{m.RemoteID}}, nil, false)
			return err
		case "139":
			_, err := p.MobileDo(ctx, a, a.Secrets["api_host"]+"/recyclebin/batchTrash", Object{"fileIds": []string{m.RemoteID}}, false)
			return err
		case "139old":
			_, err := p.MobileDo(ctx, a, "https://yun.139.com/orchestration/personalCloud/batchOprTask/v1.0/createBatchOprTask", Object{"createBatchOprTaskReq": Object{"taskType": 2, "actionType": 201, "taskInfo": Object{"newCatalogID": "", "contentInfoList": []string{m.RemoteID}, "catalogInfoList": []string{}}, "commonAccountInfo": Object{"account": a.Secrets["phone"], "accountType": 1}}}, false)
			return err
		case "quarktv":
			return ErrTrashUnsupported
		}
		return ErrTrashUnsupported
	})
}

func (p *Providers) trashAli(ctx context.Context, a *Account, id string) error {
	timer := time.NewTimer(180 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
	}
	raw, _ := json.Marshal(Object{"drive_id": a.Drive, "file_id": id})
	req, err := http.NewRequestWithContext(ctx, "POST", "https://openapi.alipan.com/adrive/v1.0/openFile/recyclebin/trash", bytes.NewReader(raw))
	if err != nil {
		return errors.New("无效的网盘接口地址")
	}
	req.Header.Set("Authorization", "Bearer "+a.Secrets["access_token"])
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := p.Client().Do(req)
	if err != nil {
		return NetworkError(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil {
		return NetworkError(err)
	}
	if len(b) > 4<<20 {
		return ProtocolError("网盘接口响应过大")
	}
	trimmed := bytes.TrimSpace(b)
	var r Object
	if len(trimmed) > 0 {
		dec := json.NewDecoder(bytes.NewReader(trimmed))
		dec.UseNumber()
		var extra any
		if dec.Decode(&r) == nil && r != nil && dec.Decode(&extra) == io.EOF {
			if AliWriteScopeCode(Str(r["code"])) {
				return ErrAliWriteScope
			}
		} else {
			r = nil
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == 403 {
			return ErrAliWriteScope
		}
		return HTTPError(resp.StatusCode, resp.Header.Get("Retry-After"), time.Now())
	}
	if len(trimmed) == 0 {
		return nil
	}
	if r == nil {
		return ProtocolError("网盘接口响应格式异常")
	}
	if err = APISuccess(r); err != nil {
		return err
	}
	if Str(r["file_id"]) != "" && Str(r["file_id"]) != id {
		return ProtocolError("阿里云盘回收站响应与请求的文件不符")
	}
	return nil
}

func (p *Providers) trash115(ctx context.Context, a *Account, id string) error {
	if !Numeric115ID(id) {
		return errors.New("115 文件 ID 无效，请重新生成索引")
	}
	r, err := p.Write115(ctx, a, "https://webapi.115.com/rb/delete", url.Values{"fid[0]": {id}, "ignore_warn": {"1"}})
	if err != nil {
		return err
	}
	return Check115(r)
}
