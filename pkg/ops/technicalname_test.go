package ops

import "testing"

func TestTechnicalName(t *testing.T) {
	for _, n := range []string{"SAP_MPL_LogLevel_Overall", "SAP_TRACE_HEADER_1798710422867_MessageType", "SAP_MessageProcessingLogID", "SAP_MessageProcessingLogConfiguration",
		"SAP_MonitoringStateProperties", "SAP_RunId", "SAP_InspectModelStepId334178", "StatusProvider_CAMEL_41603FED4037DBD-0000000000000001", "CamelToEndpoint", "lockAcquired",
		"SAP_PregeneratedMplId", "CamelStreamCacheUnitOfWork", "previousFireTime"} {
		if !TechnicalName(n) {
			t.Errorf("%s is the runtime's own", n)
		}
	}
	for _, n := range []string{"SAP_ApplicationID", "SAP_MplCorrelationId", "SAP_Sender", "SAP_MessageType", "SAP_RunIdentifier", "CamelHttpMethod", "CamelToEndpointX", "Content-Type", "orderType", "MySAP_RunId", ""} {
		if TechnicalName(n) {
			t.Errorf("%s may be the flow's", n)
		}
	}
}
