package control

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTelemetryHubPreservesHistoryAcrossScenarioChanges(t *testing.T) {
	state := NewState()
	hub := NewTelemetryHub(state.Snapshot())
	normal, err := state.SetGeneratorScenario("normal")
	if err != nil {
		t.Fatal(err)
	}
	first := hub.Publish(normal)
	stress, err := state.SetGeneratorScenario("stress")
	if err != nil {
		t.Fatal(err)
	}
	second := hub.Publish(stress)
	if second.SampleID <= first.SampleID {
		t.Fatalf("sample sequence did not advance: %d -> %d", first.SampleID, second.SampleID)
	}
	if len(second.ThroughputSeries) != len(first.ThroughputSeries) {
		t.Fatalf("history was reset: %d -> %d", len(first.ThroughputSeries), len(second.ThroughputSeries))
	}
	for index := 0; index < len(first.ThroughputSeries)-1; index++ {
		if first.ThroughputSeries[index] != second.ThroughputSeries[index] {
			t.Fatalf("historical point %d changed from %v to %v", index, first.ThroughputSeries[index], second.ThroughputSeries[index])
		}
	}
	if second.ThroughputSeries[len(second.ThroughputSeries)-1] <= first.ThroughputSeries[len(first.ThroughputSeries)-1] {
		t.Fatal("stress scenario should raise the current point without redrawing history")
	}
}

func TestTelemetryHubBuffersSlowSubscriber(t *testing.T) {
	state := NewState()
	hub := NewTelemetryHub(state.Snapshot())
	_, updates, cancel := hub.Subscribe()
	defer cancel()
	for index := 0; index < telemetryBufferSize+4; index++ {
		snapshot := state.Snapshot()
		snapshot.Runtime = fmt.Sprintf("sample-%d", index)
		hub.Publish(snapshot)
	}
	var last Snapshot
	for index := 0; index < telemetryBufferSize; index++ {
		last = <-updates
	}
	if last.SampleID != hub.Sequence() {
		t.Fatalf("slow subscriber did not receive the latest sample: %d != %d", last.SampleID, hub.Sequence())
	}
	if len(updates) != 0 {
		t.Fatal("unexpected buffered samples after drain")
	}
	cancel()
	if hub.SubscriberCount() != 0 {
		t.Fatal("subscriber was not removed")
	}
}

func TestScenarioUpdateUsesSameStreamConnection(t *testing.T) {
	state := NewState()
	hub := NewTelemetryHub(state.Snapshot())
	server := httptest.NewServer(NewHandler(state, "", hub))
	defer server.Close()
	response, err := http.Get(server.URL + "/api/v1/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if _, err := readStreamSnapshot(reader); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPut, server.URL+"/api/v1/generator/scenario", bytes.NewBufferString(`{"scenario":"stress"}`))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	controlResponse, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var controlled Snapshot
	if err := json.NewDecoder(controlResponse.Body).Decode(&controlled); err != nil {
		t.Fatal(err)
	}
	controlResponse.Body.Close()
	streamed, err := readStreamSnapshot(reader)
	if err != nil {
		t.Fatal(err)
	}
	if streamed.SampleID != controlled.SampleID || streamed.Generator.Scenario != "stress" {
		t.Fatalf("stream did not receive the control snapshot: stream=%+v control=%+v", streamed.SampleID, controlled.SampleID)
	}
	next := hub.Publish(state.Advance())
	streamed, err = readStreamSnapshot(reader)
	if err != nil {
		t.Fatal(err)
	}
	if streamed.SampleID != next.SampleID {
		t.Fatalf("stream did not remain connected for the next sample: %d != %d", streamed.SampleID, next.SampleID)
	}
}

func readStreamSnapshot(reader *bufio.Reader) (Snapshot, error) {
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return Snapshot{}, err
		}
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var snapshot Snapshot
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data: "))), &snapshot); err != nil {
			return Snapshot{}, err
		}
		return snapshot, nil
	}
}
