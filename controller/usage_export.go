package controller

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/InfinRatio/a1o-platform/common/ctxkey"
	"github.com/InfinRatio/a1o-platform/model"
	"github.com/gin-gonic/gin"
)

const maxUsageExportRows = 10000

// Spreadsheet applications may interpret text cells as formulae even if
// CSV-quoted. Neutralize formula prefixes in all user-influenced strings.
func safeCSVText(value string) string {
	s := strings.TrimLeft(value, " \t\r\n")
	if len(value) != len(s) || strings.HasPrefix(s, "=") || strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "@") {
		return "'" + value
	}
	return value
}

func ExportUserUsageCSV(c *gin.Context) {
	start, err := parseUsageDate(c.Query("start_timestamp"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid timestamp"})
		return
	}
	end, err := parseUsageDate(c.Query("end_timestamp"))
	if err != nil || (start > end && end != 0) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid timestamp range"})
		return
	}
	logs, err := model.UserConsumeExportRows(c.Request.Context(), c.GetInt(ctxkey.Id), start, end, c.Query("model_name"), c.Query("token_name"), maxUsageExportRows+1)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "usage unavailable"})
		return
	}
	if len(logs) > maxUsageExportRows {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "code": "usage_export_too_large", "message": "Choose a narrower date or model filter (10,000 row limit)"})
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", "attachment; filename=a1o-usage.csv")
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"time_utc", "model", "token_name", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "cache_write_1h_tokens", "charged_quota", "usage_state", "charge_basis", "request_id"})
	for _, row := range logs {
		if err = w.Write([]string{
			time.Unix(row.CreatedAt, 0).UTC().Format(time.RFC3339),
			safeCSVText(row.ModelName), safeCSVText(row.TokenName), strconv.Itoa(row.PromptTokens), strconv.Itoa(row.CompletionTokens),
			strconv.FormatInt(row.CacheReadTokens, 10), strconv.FormatInt(row.CacheWriteTokens, 10), strconv.FormatInt(row.CacheWrite1hTokens, 10),
			strconv.Itoa(row.Quota), safeCSVText(row.UsageState), safeCSVText(row.ChargeBasis), safeCSVText(row.RequestId),
		}); err != nil {
			break
		}
	}
	w.Flush()
}

func parseUsageDate(s string) (int64, error) {
	if s == "" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}
