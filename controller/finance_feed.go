package controller

import (
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func financeFeedPeriod(c *gin.Context, days int) (int64, int64, bool) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	start, err := time.ParseInLocation(time.DateOnly, c.Query("from"), zone)
	end, lastErr := time.ParseInLocation(time.DateOnly, c.Query("to"), zone)
	if err != nil || lastErr != nil || start.After(end) || end.After(time.Now()) || !end.Before(start.AddDate(0, 0, days)) {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid financial date range"))
		return 0, 0, false
	}
	return start.Unix(), end.AddDate(0, 0, 1).Unix(), true
}

func GetFinanceUsage(c *gin.Context) {
	from, to, ok := financeFeedPeriod(c, 7)
	if !ok {
		return
	}
	usage, err := model.ReadFinanceUsage(from, to)
	if err != nil {
		financeFailure(c, err)
		return
	}
	common.ApiSuccess(c, usage)
}
func GetFinancePayments(c *gin.Context) {
	from, to, ok := financeFeedPeriod(c, 31)
	if !ok {
		return
	}
	receipts, err := model.ReadFinancePayments(from, to)
	if err != nil {
		financeFailure(c, err)
		return
	}
	common.ApiSuccess(c, receipts)
}
