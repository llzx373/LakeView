package control

// cloneSlice 复制切片，并保证「非 nil 输入得到非 nil 输出」。
//
// 用 `append([]T(nil), in...)` 复制时，空切片会退化为 nil，JSON 序列化后变成
// null。前端把 null 与「未采集」等价处理，于是「已采集但当前为空」的集合会被
// 误读成缺失，甚至在对数组取 length / map 时抛错（数据链路页曾因此整页白屏）。
// 这里把空切片保留为空数组，同时让真正的 nil（未采集）继续保持 null，
// 语义不被改写。
func cloneSlice[T any](in []T) []T {
	if in == nil {
		return nil
	}
	out := make([]T, len(in))
	copy(out, in)
	return out
}
