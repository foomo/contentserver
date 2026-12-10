package handler

import (
	"time"

	"github.com/foomo/contentserver/v2/client"
	"github.com/foomo/contentserver/v2/pkg/metrics"
)

func observeRequest(route client.Route, source string, start time.Time, failed bool) {
	result := "success"
	if failed {
		result = "error"
	}

	metrics.ServiceRequestCounter.WithLabelValues(string(route), result, source).Inc()
	metrics.ServiceRequestDuration.WithLabelValues(string(route), result, source).Observe(time.Since(start).Seconds())
}
