package service

import (
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var lotteryPoolTaskOnce sync.Once

// StartLotteryPoolTask runs on the master node every minute and generates
// today's UTC+8 lottery prize pool after the 00:05 settlement window.
func StartLotteryPoolTask() {
	if !common.IsMasterNode {
		return
	}
	lotteryPoolTaskOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				if _, _, err := model.EnsureTodayLotteryPool(); err != nil {
					common.SysError(common.LogText("lottery pool generation failed: %s", err.Error()))
				}
				<-ticker.C
			}
		}()
	})
}
