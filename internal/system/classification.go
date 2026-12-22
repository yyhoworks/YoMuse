package system

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/yyhoworks/YoMuse/internal/httpx"
)

func (s *Service) registerClassificationExtraRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/media/classification/validate", s.handleValidateClassificationPolicy)
	mux.HandleFunc("POST /api/v1/media/classification/preview", s.handlePreviewClassificationPolicy)
	mux.HandleFunc("POST /api/v1/media/classification/impact", s.handleImpactClassificationPolicy)
	mux.HandleFunc("POST /api/v1/media/classification/rollback/{revision}", s.handleRollbackClassificationPolicy)
}

func (s *Service) loadClassificationEnvelope(ctx context.Context) (active map[string]any, rev int, history []map[string]any) {
	rev = 1
	history = []map[string]any{}
	if s.store != nil {
		if raw, ok, _ := s.store.GetSetting(ctx, "MediaClassificationPolicy"); ok && strings.TrimSpace(raw) != "" {
			var env map[string]any
			if json.Unmarshal([]byte(raw), &env) == nil {
				if a, ok := env["active"].(map[string]any); ok && a != nil {
					active = a
				}
				if r, ok := env["revision"].(float64); ok && int(r) >= 1 {
					rev = int(r)
				} else if active != nil {
					if ar, ok := active["revision"].(float64); ok && int(ar) >= 1 {
						rev = int(ar)
					}
				}
				if hist, ok := env["history"].([]any); ok {
					for _, h := range hist {
						if hm, ok := h.(map[string]any); ok {
							history = append(history, hm)
						}
					}
				}
			}
		}
	}
	if active == nil {
		rawYAML := ""
		if s.store != nil {
			rawYAML, _, _ = s.store.GetSetting(ctx, "category.yaml")
		}
		active = map[string]any{
			"schema_version":  2,
			"revision":        rev,
			"mode":            "first_match",
			"enrichment_mode": "primary_only",
			"categories":      parseCategoryYAMLToClassification(rawYAML),
			"rules":           []any{},
			"fallbacks":       map[string]any{},
			"field_aliases":   map[string]any{},
		}
	}
	return active, rev, history
}

func (s *Service) handleValidateClassificationPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Policy map[string]any `json:"policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的分类策略校验请求")
		return
	}
	valid, issues := validatePolicyStruct(body.Policy)
	httpx.OK(w, map[string]any{
		"valid":  valid,
		"issues": issues,
	})
}

func (s *Service) handlePreviewClassificationPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Input  map[string]any `json:"input"`
		Policy map[string]any `json:"policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的分类预览请求")
		return
	}
	active, rev, _ := s.loadClassificationEnvelope(r.Context())
	policy := body.Policy
	if policy == nil {
		policy = active
	}
	facts := normalizePreviewFacts(body.Input)
	result, trace := evaluateClassification(policy, facts, rev)
	httpx.OK(w, map[string]any{
		"facts":    facts,
		"result":   result,
		"trace":    trace,
		"warnings": []any{},
	})
}

func (s *Service) handleImpactClassificationPolicy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ExpectedRevision int              `json:"expected_revision"`
		Policy           map[string]any   `json:"policy"`
		SampleLimit      int              `json:"sample_limit"`
		ExampleLimit     int              `json:"example_limit"`
		Samples          []map[string]any `json:"samples"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.Fail(w, http.StatusBadRequest, "无效的分类影响分析请求")
		return
	}
	active, rev, _ := s.loadClassificationEnvelope(r.Context())
	if body.ExpectedRevision > 0 && body.ExpectedRevision != rev {
		httpx.RawJSON(w, http.StatusConflict, map[string]any{
			"success": false,
			"message": "分类策略版本已变化，请刷新后重试",
			"data": map[string]any{
				"code":              "classification_revision_conflict",
				"expected_revision": body.ExpectedRevision,
				"current_revision":  rev,
			},
		})
		return
	}
	limit := body.SampleLimit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	exampleLimit := body.ExampleLimit
	if exampleLimit <= 0 || exampleLimit > 50 {
		exampleLimit = 20
	}

	samples := body.Samples
	sampleSource := "request"
	if len(samples) == 0 {
		sampleSource = "recent_history"
		if s.store != nil {
			if rows, err := s.store.DB().QueryContext(r.Context(), `
				SELECT media_type, title, year, tmdb_id FROM transfer_history WHERE status = 1 ORDER BY id DESC LIMIT ?
			`, limit); err == nil {
				for rows.Next() {
					var mt, title, year string
					var tmdbID int
					if rows.Scan(&mt, &title, &year, &tmdbID) == nil {
						samples = append(samples, map[string]any{
							"identity": map[string]any{"media_source": "themoviedb", "media_id": strconv.Itoa(tmdbID), "title": title},
							"media":    map[string]any{"media_type": mt, "year": year},
						})
					}
				}
				_ = rows.Close()
			}
		}
	}

	prevCounts := map[string]int{}
	candCounts := map[string]int{}
	changes := []map[string]any{}
	changedCount := 0
	unchangedCount := 0
	catChangedCount := 0

	catLabel := func(res map[string]any) string {
		if eff, ok := res["effective"].(map[string]any); ok && eff != nil {
			if p, ok := eff["category_path"].([]string); ok && len(p) > 0 {
				return strings.Join(p, "/")
			}
		}
		return "未分类"
	}

	for _, sample := range samples {
		prevRes, _ := evaluateClassification(active, sample, rev)
		candRes, _ := evaluateClassification(body.Policy, sample, rev+1)
		pl := catLabel(prevRes)
		cl := catLabel(candRes)
		prevCounts[pl]++
		candCounts[cl]++
		if pl != cl {
			changedCount++
			catChangedCount++
			if len(changes) < exampleLimit {
				ident, _ := sample["identity"].(map[string]any)
				media, _ := sample["media"].(map[string]any)
				changes = append(changes, map[string]any{
					"identity":       ident,
					"media_type":     media["media_type"],
					"title":          ident["title"],
					"changed_fields": []string{"category_path"},
					"previous":       prevRes,
					"candidate":      candRes,
				})
			}
		} else {
			unchangedCount++
		}
	}

	httpx.OK(w, map[string]any{
		"estimated":               true,
		"sampled_at":              time.Now().UTC().Format(time.RFC3339),
		"sample_source":           sampleSource,
		"baseline_revision":       rev,
		"candidate_revision":      rev + 1,
		"requested_limit":         limit,
		"scanned_count":           len(samples),
		"skipped_count":           0,
		"unresolved_count":        0,
		"truncated":               false,
		"sample_count":            len(samples),
		"changed_count":           changedCount,
		"unchanged_count":         unchangedCount,
		"category_changed_count":  catChangedCount,
		"path_only_changed_count": 0,
		"rule_changed_only_count": 0,
		"became_fallback_count":   0,
		"partial_count":           0,
		"degraded_count":          0,
		"previous_categories":     prevCounts,
		"candidate_categories":    candCounts,
		"groups":                  []any{},
		"changes":                 changes,
		"warnings":                []string{},
	})
}

func (s *Service) handleRollbackClassificationPolicy(w http.ResponseWriter, r *http.Request) {
	targetRev, err := strconv.Atoi(strings.TrimSpace(r.PathValue("revision")))
	if err != nil || targetRev <= 0 {
		httpx.Fail(w, http.StatusBadRequest, "无效的目标版本号")
		return
	}
	var body struct {
		ExpectedRevision int `json:"expected_revision"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)

	s.rulesMu.Lock()
	defer s.rulesMu.Unlock()

	_, curRev, history := s.loadClassificationEnvelope(r.Context())
	if body.ExpectedRevision > 0 && body.ExpectedRevision != curRev {
		httpx.RawJSON(w, http.StatusConflict, map[string]any{
			"success": false,
			"message": "分类策略版本已变化，请刷新后重试",
			"data": map[string]any{
				"code":              "classification_revision_conflict",
				"expected_revision": body.ExpectedRevision,
				"current_revision":  curRev,
			},
		})
		return
	}
	var targetSnap map[string]any
	for _, snap := range history {
		if rv, ok := snap["revision"].(float64); ok && int(rv) == targetRev {
			targetSnap = snap
			break
		}
	}
	if targetSnap == nil {
		httpx.Fail(w, http.StatusNotFound, fmt.Sprintf("未找到历史版本 #%d", targetRev))
		return
	}

	// Deep clone snapshot and publish as a new monotonic revision.
	rawSnap, _ := json.Marshal(targetSnap)
	var restored map[string]any
	_ = json.Unmarshal(rawSnap, &restored)
	nextRev := curRev + 1
	restored["revision"] = nextRev
	restored["updated_at"] = time.Now().Format(time.RFC3339)

	var newHistEntry map[string]any
	rawNew, _ := json.Marshal(restored)
	_ = json.Unmarshal(rawNew, &newHistEntry)
	nextHistory := append([]map[string]any{newHistEntry}, history...)
	if len(nextHistory) > 20 {
		nextHistory = nextHistory[:20]
	}
	envelope := map[string]any{
		"active":   restored,
		"revision": nextRev,
		"history":  nextHistory,
	}
	b, _ := json.Marshal(envelope)
	if err := s.store.SetSetting(r.Context(), "MediaClassificationPolicy", string(b)); err != nil {
		httpx.Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	httpx.OK(w, map[string]any{
		"restored_from_revision": targetRev,
		"policy":                 restored,
	})
}
