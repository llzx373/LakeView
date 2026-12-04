package control

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCloneSliceKeepsEmptyArrayDistinctFromNil(t *testing.T) {
	if got := cloneSlice[string](nil); got != nil {
		t.Fatalf("nil 输入应保持 nil，得到 %#v", got)
	}
	empty := cloneSlice([]string{})
	if empty == nil {
		t.Fatal("空切片输入必须返回非 nil，否则 JSON 会退化为 null")
	}
	if len(empty) != 0 {
		t.Fatalf("空切片输入不应凭空产生元素：%#v", empty)
	}
	source := []int{1, 2, 3}
	copied := cloneSlice(source)
	copied[0] = 99
	if source[0] != 1 {
		t.Fatal("cloneSlice 必须是深拷贝，不能与源切片共享底层数组")
	}
	encoded, err := json.Marshal(struct {
		Items []string `json:"items"`
	}{Items: empty})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"items":[]`) {
		t.Fatalf("空切片必须序列化为 []，得到 %s", string(encoded))
	}
}

// 前端按 JSON 字段名取值，字段名大小写不一致会在运行期变成 undefined 并抛出
// 「reading 'toFixed' of undefined」。这里固定 SkewThreshold 的字段名契约。
func TestSkewThresholdJSONFieldNames(t *testing.T) {
	payload, err := json.Marshal(SkewThreshold{HottestShareMax: 0.35, P95P50RatioMax: 2.5, Source: "演示阈值"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(payload)
	for _, key := range []string{`"hottestShareMax"`, `"p95P50RatioMax"`, `"source"`} {
		if !strings.Contains(text, key) {
			t.Errorf("SkewThreshold 必须输出 %s，实际为 %s", key, text)
		}
	}
	// 大小写混用的旧写法会让前端读到 undefined，必须保持单一命名。
	if strings.Contains(text, `"p95p50RatioMax"`) {
		t.Errorf("SkewThreshold 不得同时输出小写变体：%s", text)
	}
}

// 数据链路页曾因为「已采集但为空」的分区清单退化为 null 而整页白屏，
// 这里固定住契约：已采集的空集合必须是 []，未采集的才是 null。
func TestDeclarativeDetailKeepsEmptyArraysInsteadOfNull(t *testing.T) {
	state := NewState()
	record, err := state.DeclarativeObjectDetail("dt-growth-funnel")
	if err != nil {
		t.Fatalf("读取声明式对象详情失败: %v", err)
	}
	if record.Value == nil {
		t.Fatal("演示数据必须返回详情")
	}
	if record.Value.FreezeBackfill.Range.Partitions == nil {
		t.Fatal("已采集的冻结范围分区清单必须是空切片而不是 nil")
	}
	payload, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), `"partitions":null`) {
		t.Fatalf("详情载荷不得把已采集的空分区清单序列化为 null：%s", string(payload))
	}
	if !strings.Contains(string(payload), `"partitions":[]`) {
		t.Fatalf("详情载荷应以空数组表达已采集但无分区的集合：%s", string(payload))
	}
	plain, err := json.Marshal(record.Value.FreezeBackfill.Range)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plain), `"partitions":[]`) {
		t.Fatalf("冻结范围自身也必须是空数组：%s", string(plain))
	}
}
