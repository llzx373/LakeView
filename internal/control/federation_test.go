package control

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func validFederationDraft() FederationPlanDraft {
	return FederationPlanDraft{
		Intent: "接入 Iceberg 订单域，只读，并人工复核敏感字段。", Kind: "catalog", Provider: "iceberg-rest",
		Name: "orders_federation", Endpoint: "https://iceberg.internal:8181", Database: "s3://warehouse/orders",
		Access: "read-only", ExcludeSensitive: true,
	}
}

func TestFederationEvidenceOriginsAndQueryTotals(t *testing.T) {
	snapshot := NewState().Snapshot()
	if snapshot.Federation.Connections == nil || snapshot.Federation.Plans == nil {
		t.Fatal("federation collections must be encoded as arrays")
	}
	if len(snapshot.Federation.Connections) != 3 {
		t.Fatalf("unexpected connection count: %d", len(snapshot.Federation.Connections))
	}
	for _, connection := range snapshot.Federation.Connections {
		if connection.Capabilities == nil || connection.Health == nil || connection.Mappings == nil {
			t.Fatalf("connection collections must remain JSON arrays after cloning: %+v", connection)
		}
	}
	configured := snapshot.Federation.Connections[2]
	if configured.Origin != "configuration" || configured.Status != "unverified" || len(configured.Mappings) != 0 {
		t.Fatalf("configuration-only catalog was presented as verified: %+v", configured)
	}
	query := snapshot.Federation.Connections[1].Query
	if query == nil || query.Origin != "demo" {
		t.Fatal("recorded query evidence must remain marked as demo")
	}
	total := 0.0
	for _, stage := range query.Stages {
		if stage.LatencyMS != nil {
			total += *stage.LatencyMS
		}
	}
	if query.TotalLatencyMS == nil || math.Abs(total-*query.TotalLatencyMS) > .01 {
		t.Fatalf("query stages %.2f do not match total %.2f", total, *query.TotalLatencyMS)
	}
}

func TestFederationPlanValidationAndSQLBoundaries(t *testing.T) {
	draft := validFederationDraft()
	draft.Name = "invalid-name"
	if _, err := BuildFederationPlan(draft, time.Now()); err == nil {
		t.Fatal("expected an invalid local identifier to be rejected")
	}
	draft = validFederationDraft()
	draft.Provider = "postgres"
	if _, err := BuildFederationPlan(draft, time.Now()); err == nil {
		t.Fatal("expected a catalog/postgres mismatch to be rejected")
	}
	draft = validFederationDraft()
	draft.Endpoint = "https://example.internal\nDROP TABLE orders"
	if _, err := BuildFederationPlan(draft, time.Now()); err == nil {
		t.Fatal("expected multiline endpoint to be rejected")
	}
	draft = validFederationDraft()
	draft.Endpoint = "https://iceberg.internal/team's"
	plan, err := BuildFederationPlan(draft, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.SQL, "team''s") || plan.Status != "saved" || plan.Origin != "local-planner" {
		t.Fatalf("SQL literal or plan status invalid: %+v", plan)
	}
	for _, step := range plan.Steps {
		if step.Status != "pending" {
			t.Fatalf("generated step must remain pending: %+v", step)
		}
	}
	joinedWarnings := strings.Join(plan.Warnings, "\n")
	if !strings.Contains(joinedWarnings, "未调用模型") || !strings.Contains(joinedWarnings, "敏感字段") {
		t.Fatalf("missing transparency warnings: %s", joinedWarnings)
	}

	postgres := validFederationDraft()
	postgres.Kind, postgres.Provider, postgres.Name = "fdw", "postgres", "orders_fdw"
	postgres.Endpoint, postgres.Database = "postgres.internal", "orders"
	plan, err = BuildFederationPlan(postgres, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.SQL, "updatable 'false'") || strings.Contains(plan.SQL, "password '") {
		t.Fatalf("postgres plan does not preserve read-only/credential boundaries: %s", plan.SQL)
	}
}

func TestFederationPreviewSaveAndDeleteAPI(t *testing.T) {
	state := NewState()
	server := httptest.NewServer(NewHandler(state, ""))
	defer server.Close()
	payload, err := json.Marshal(validFederationDraft())
	if err != nil {
		t.Fatal(err)
	}
	previewResponse, err := http.Post(server.URL+"/api/v1/federation/plans/preview", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer previewResponse.Body.Close()
	if previewResponse.StatusCode != http.StatusOK {
		t.Fatalf("preview status = %d", previewResponse.StatusCode)
	}
	var preview FederationPlan
	if err := json.NewDecoder(previewResponse.Body).Decode(&preview); err != nil {
		t.Fatal(err)
	}
	if preview.Status != "preview" || preview.SQL == "" || len(state.Snapshot().Federation.Plans) != 0 {
		t.Fatalf("preview mutated saved state or omitted SQL: %+v", preview)
	}
	saveResponse, err := http.Post(server.URL+"/api/v1/federation/plans", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer saveResponse.Body.Close()
	if saveResponse.StatusCode != http.StatusCreated {
		t.Fatalf("save status = %d", saveResponse.StatusCode)
	}
	var saved Snapshot
	if err := json.NewDecoder(saveResponse.Body).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Federation.Plans) != 1 || saved.Federation.Plans[0].Status != "saved" || len(saved.Federation.Connections) != 3 {
		t.Fatalf("save created a fake connection or omitted plan: %+v", saved.Federation)
	}
	request, err := http.NewRequest(http.MethodDelete, server.URL+"/api/v1/federation/plans/"+saved.Federation.Plans[0].ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	deleteResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer deleteResponse.Body.Close()
	if deleteResponse.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", deleteResponse.StatusCode)
	}
	var deleted Snapshot
	if err := json.NewDecoder(deleteResponse.Body).Decode(&deleted); err != nil {
		t.Fatal(err)
	}
	if deleted.Federation.Plans == nil || len(deleted.Federation.Plans) != 0 {
		t.Fatalf("saved plan was not removed: %+v", deleted.Federation.Plans)
	}
}

func TestFederationSnapshotDeepCopy(t *testing.T) {
	state := NewState()
	if _, err := state.SaveFederationPlan(validFederationDraft()); err != nil {
		t.Fatal(err)
	}
	first := state.Snapshot()
	first.Federation.Connections[0].Health[0].Detail = "mutated"
	first.Federation.Connections[0].Mappings[0].LocalName = "mutated"
	first.Federation.Plans[0].Steps[0].Title = "mutated"
	second := state.Snapshot()
	if second.Federation.Connections[0].Health[0].Detail == "mutated" || second.Federation.Connections[0].Mappings[0].LocalName == "mutated" || second.Federation.Plans[0].Steps[0].Title == "mutated" {
		t.Fatal("snapshot consumers can mutate shared federation state")
	}
}
