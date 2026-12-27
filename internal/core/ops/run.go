package ops

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/abcdlsj/hark/internal/core/curlx"
	"github.com/abcdlsj/hark/internal/core/exec"
	"github.com/abcdlsj/hark/internal/core/history"
	"github.com/abcdlsj/hark/internal/core/model"
)

// AdhocID is the history label for one-off cURL runs.
const AdhocID = "_adhoc"

// RunParams describes one execution. API runs an editor buffer that may not be
// saved yet; its ID is only used as the history label.
type RunParams struct {
	ID          string
	API         *model.API
	Curl        string
	DerivedFrom string
	Env         string
	Overrides   map[string]string
	Actor       string
	Timeout     time.Duration
	Insecure    bool
}

// RunOutput is a result plus the history row it produced.
type RunOutput struct {
	Result *exec.Result
	LogID  int64
	Log    *history.Log
}

// Run executes a saved API or a one-off cURL command and records it.
func (o *Ops) Run(ctx context.Context, p RunParams) (*RunOutput, error) {
	req := &curlx.Request{}
	apiID := strings.TrimSpace(p.ID)
	derivedFrom := strings.TrimSpace(p.DerivedFrom)

	switch {
	case p.API != nil:
		req = RequestFromAPI(p.API)
		if p.Insecure {
			req.Insecure = true
		}
		if apiID == "" {
			apiID = AdhocID
		}
	case strings.TrimSpace(p.Curl) != "":
		parsed, err := curlx.Parse(p.Curl)
		if err != nil {
			return nil, err
		}
		req = &parsed.Request
		if apiID == "" {
			apiID = AdhocID
		}
	case apiID != "":
		api, err := o.Store.Load(apiID)
		if err != nil {
			return nil, err
		}
		req = RequestFromAPI(api)
	default:
		return nil, fmt.Errorf("nothing to run: pass an api id, --curl, or --stdin")
	}

	resolver, err := o.Resolver(p.Env, p.Overrides)
	if err != nil {
		return nil, err
	}
	actor := strings.TrimSpace(p.Actor)
	if actor == "" {
		actor = o.Actor
	}
	res, err := exec.Do(ctx, exec.Options{
		Request:  req,
		Resolver: resolver,
		Timeout:  p.Timeout,
		Actor:    actor,
		APIID:    apiID,
	})
	if err != nil {
		return nil, err
	}

	// Compute diff against base saved API when explicitly derived (--from) or
	// when running a modified buffer of an existing saved API.
	var diff *history.RequestDiff
	baseID := derivedFrom
	if baseID == "" && p.API != nil && apiID != "" && apiID != AdhocID {
		baseID = apiID
	}
	if baseID != "" {
		if baseAPI, loadErr := o.Store.Load(baseID); loadErr == nil {
			diff = DiffRequest(baseAPI, req, resolver)
			if derivedFrom == "" && diff != nil && !diff.IsEmpty() {
				derivedFrom = baseID
			}
		}
	}

	maskedSnap, hasSecrets := exec.MaskRequest(req, resolver)
	var sealed []byte
	if hasSecrets {
		sealed, _ = o.sealRequest(req)
	}

	logRow := history.Record(res)
	logRow.DerivedFrom = derivedFrom
	logRow.RequestDiff = diff
	logRow.RequestSnapshot = maskedSnap
	logRow.RequestSealed = sealed
	logRow.HasSecrets = hasSecrets

	id, err := o.recordLog(logRow)
	if err != nil {
		return nil, err
	}
	return &RunOutput{Result: res, LogID: id, Log: logRow}, nil
}

// RequestFromAPI converts a saved API into the wire form used by the executor.
func RequestFromAPI(api *model.API) *curlx.Request {
	return &curlx.Request{
		Method: api.Method, URL: api.URL, Query: api.Query,
		Headers: api.Headers, Body: api.Body, Auth: api.Auth, Resolve: api.Resolve,
	}
}
