package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/history"
	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/secret"
)

// RerunParams configures re-executing a recorded history run.
type RerunParams struct {
	RunID     int64
	Env       string
	Overrides map[string]string
	Actor     string
}

// HistorySaveParams configures promoting a recorded history run to a saved API.
type HistorySaveParams struct {
	RunID   int64
	APIID   string
	Name    string
	AutoVar bool
	Env     string
	Actor   string
}

// HistoryList returns execution records matching f, newest first.
func (o *Ops) HistoryList(f history.Filter) ([]history.Log, error) {
	return o.DB.List(f)
}

// HistoryGet loads one execution record plus its request snapshot. By default
// sensitive values are masked; set reveal to unseal the encrypted payload.
func (o *Ops) HistoryGet(id int64, reveal bool) (*history.Log, *curlx.Request, error) {
	log, err := o.DB.Get(id)
	if err != nil {
		return nil, nil, err
	}
	if reveal {
		req, err := o.unsealRequest(log)
		if err != nil {
			return nil, nil, err
		}
		return log, req, nil
	}
	return log, requestFromLog(log), nil
}

// HistoryExportCurl renders a recorded run as a cURL command. Sensitive values
// are masked unless reveal is true.
func (o *Ops) HistoryExportCurl(id int64, reveal bool) (string, error) {
	_, req, err := o.HistoryGet(id, reveal)
	if err != nil {
		return "", err
	}
	if req == nil {
		return "", fmt.Errorf("history run #%d has no request snapshot", id)
	}
	return curlx.Export(req, curlx.ExportOptions{}), nil
}

// HistoryRerun re-executes a recorded run using its unsealed request snapshot
// (so hardcoded secrets still work) and appends a new history record.
func (o *Ops) HistoryRerun(ctx context.Context, p RerunParams) (*RunOutput, error) {
	log, req, err := o.HistoryGet(p.RunID, true)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("history run #%d has no replayable request", p.RunID)
	}

	env := strings.TrimSpace(p.Env)
	if env == "" {
		env = log.Env
	}
	api := &model.API{
		ID:      log.APIID,
		Method:  req.Method,
		URL:     req.URL,
		Query:   req.Query,
		Headers: req.Headers,
		Body:    req.Body,
		Auth:    req.Auth,
		Resolve: req.Resolve,
	}
	apiID := log.APIID
	if apiID == "" {
		apiID = AdhocID
	}
	return o.Run(ctx, RunParams{
		ID:          apiID,
		API:         api,
		DerivedFrom: log.DerivedFrom,
		Env:         env,
		Overrides:   p.Overrides,
		Actor:       p.Actor,
		Insecure:    req.Insecure,
	})
}

// HistorySave promotes a recorded history run into a saved collection API.
func (o *Ops) HistorySave(p HistorySaveParams) (*SaveResult, error) {
	log, req, err := o.HistoryGet(p.RunID, true)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, fmt.Errorf("history run #%d has no request snapshot to save", p.RunID)
	}
	env := strings.TrimSpace(p.Env)
	if env == "" {
		env = log.Env
	}
	api := &model.API{
		ID:      p.APIID,
		Name:    p.Name,
		Method:  req.Method,
		URL:     req.URL,
		Query:   req.Query,
		Headers: req.Headers,
		Body:    req.Body,
		Auth:    req.Auth,
		Resolve: req.Resolve,
	}
	return o.Save(SaveParams{
		ID:      p.APIID,
		Name:    p.Name,
		API:     api,
		AutoVar: p.AutoVar,
		Env:     env,
		Actor:   p.Actor,
	})
}

func (o *Ops) sealRequest(req *curlx.Request) ([]byte, error) {
	if req == nil || o.Secrets == nil {
		return nil, nil
	}
	key, err := o.Secrets.HistoryKey()
	if err != nil {
		return nil, err
	}
	plain, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return secret.Seal(key, plain)
}

func (o *Ops) unsealRequest(log *history.Log) (*curlx.Request, error) {
	if log == nil {
		return nil, nil
	}
	if len(log.RequestSealed) > 0 && o.Secrets != nil {
		key, err := o.Secrets.HistoryKey()
		if err != nil {
			return nil, fmt.Errorf("unlock history secrets: %w", err)
		}
		plain, err := secret.Open(key, log.RequestSealed)
		if err != nil {
			return nil, fmt.Errorf("decrypt history run #%d: %w", log.ID, err)
		}
		var req curlx.Request
		if err := json.Unmarshal(plain, &req); err != nil {
			return nil, fmt.Errorf("decode history run #%d: %w", log.ID, err)
		}
		return &req, nil
	}
	return requestFromLog(log), nil
}

// requestFromLog returns the masked snapshot if present, or synthesizes a
// best-effort Request for legacy rows recorded before snapshots existed.
func requestFromLog(log *history.Log) *curlx.Request {
	if log == nil {
		return nil
	}
	if log.RequestSnapshot != nil {
		return log.RequestSnapshot
	}
	req := &curlx.Request{
		Method: log.Method,
		URL:    log.URL,
	}
	for k, vals := range log.RequestHeaders {
		for _, v := range vals {
			req.Headers = append(req.Headers, model.KV{Key: k, Value: v})
		}
	}
	return req
}
