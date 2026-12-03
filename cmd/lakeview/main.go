package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"lakeview/internal/control"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	state := control.NewState()
	// 步骤 10：加载已有长期历史（分钟/小时/天级）并挂载到状态上。
	// 历史目录由 LAKEVIEW_DATA_DIR 指定，默认 data；LAKEVIEW_HISTORY_SEED=demo
	// 才会写入标注为 origin=demo 的演示种子，默认关闭。
	history := control.NewHistoryStore(control.HistoryStoreOptionsFromEnv())
	if err := history.Load(); err != nil {
		log.Printf("长期历史加载失败（将以空历史启动）: %v", err)
	} else {
		if problems := history.Problems(); len(problems) > 0 {
			log.Printf("长期历史加载完成，跳过 %d 个问题分片/行", len(problems))
		}
	}
	state.SetHistoryStore(history)
	hub := control.NewTelemetryHub(state.Snapshot())
	collector := control.NewCollector(state)
	go collector.Run(ctx)
	go advance(ctx, state, hub)
	// 历史落盘使用独立协程：采样只读最近一次快照，不推进生成器，
	// 因此不会改变 2 秒一次的 SSE 推送频率。
	go control.RunHistoryRecorder(ctx, state, history, control.HistoryRecorderInterval)

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	uiDist := os.Getenv("UI_DIST")
	if uiDist == "" {
		uiDist = "web/dist"
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           control.NewHandler(state, uiDist, hub),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("LakeView control plane listening on %s", addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func advance(ctx context.Context, state *control.State, hub *control.TelemetryHub) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			hub.Publish(state.Advance())
		}
	}
}
