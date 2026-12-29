package queries

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/360EntSecGroup-Skylar/excelize"
	xshared "github.com/rdkcentral/xconfadmin/shared"
	"github.com/rdkcentral/xconfwebconfig/db"
	xwhttp "github.com/rdkcentral/xconfwebconfig/http"
	"github.com/rdkcentral/xconfwebconfig/shared"
	xestb "github.com/rdkcentral/xconfwebconfig/shared/estbfirmware"
	corefw "github.com/rdkcentral/xconfwebconfig/shared/firmware"
	"github.com/stretchr/testify/assert"
)

// helper for XResponseWriter body
func makeFirmwareReportXW(obj any) (*httptest.ResponseRecorder, *xwhttp.XResponseWriter) {
	rr := httptest.NewRecorder()
	xw := xwhttp.NewXResponseWriter(rr)
	if obj != nil {
		b, _ := json.Marshal(obj)
		xw.SetBody(string(b))
	}
	return rr, xw
}

func TestPostFirmwareRuleReportPageHandler_ResponseWriterCastError(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/firmware/report", nil)
	rr := httptest.NewRecorder()
	PostFirmwareRuleReportPageHandler(rr, r)
	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

func TestPostFirmwareRuleReportPageHandler_BadJSON(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/firmware/report", nil)
	rr := httptest.NewRecorder()
	xw := xwhttp.NewXResponseWriter(rr)
	xw.SetBody("[not json")
	PostFirmwareRuleReportPageHandler(xw, r)
	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

func TestGetMacAddresses(t *testing.T) {
	listId := "macList1"
	macA := "AA:BB:CC:DD:EE:01"
	macB := "AA:BB:CC:DD:EE:02"
	macSingle := "AA:BB:CC:DD:EE:FF"
	// Persist list
	namedList := shared.NewGenericNamespacedList(listId, shared.MacList, []string{macA, macB})
	_ = xshared.SetOneInDao(db.TABLE_GENERIC_NS_LIST, namedList.ID, namedList)

	// Build firmware rule JSON with two compound parts: one IN_LIST (listId) and one IS (macSingle)
	ruleJSON := `{
            "id": "rule-1",
            "name": "mac rule",
            "rule": {
                "negated": false,
                "condition": {
                    "freeArg": {"type": "STRING", "name": "eStbMac"},
                    "operation": "IN_LIST",
                    "fixedArg": {"bean": {"value": {"java.lang.String": "` + listId + `"}}}
                },
                "compoundParts": [
                    {"negated": false,
                        "relation": "AND",
                        "condition": {"freeArg": {"type": "STRING", "name": "eStbMac"}, "operation": "IS", "fixedArg": {"bean": {"value": {"java.lang.String": "` + macSingle + `"}}}},
                        "compoundParts": []}
                ]
            },
            "applicableAction": {"type": ".RuleAction", "actionType": "RULE", "configId": "cfg1", "configEntries": [], "active": true, "useAccountPercentage": false, "firmwareCheckRequired": false, "rebootImmediately": false},
            "type": "IV_RULE",
            "active": true,
            "applicationType": "stb"
        }`
	fr := &corefw.FirmwareRule{}
	_ = json.Unmarshal([]byte(ruleJSON), fr)

	macs := getMacAddresses(db.GetDefaultTenantId(), []interface{}{fr})
	assert.Len(t, macs, 3)
}

func TestFilterReportPageRulesByApplicationType(t *testing.T) {
	stbRule := &corefw.FirmwareRule{ApplicationType: "stb"}
	rdkcloudRule := &corefw.FirmwareRule{ApplicationType: "rdkcloud"}
	rules := []interface{}{stbRule, rdkcloudRule}

	filtered := filterReportPageRulesByApplicationType(rules, "stb")
	assert.Len(t, filtered, 1)
	assert.Same(t, stbRule, filtered[0])

	assert.Len(t, filterReportPageRulesByApplicationType(rules, "rdkcloud"), 1)
	assert.Len(t, filterReportPageRulesByApplicationType(rules, shared.ALL), 2)
}

func TestPostFirmwareRuleReportPageHandlerFiltersPersistedRules(t *testing.T) {
	xshared.DeleteAllEntities(t)
	stbMAC := "AA:BB:CC:DD:EE:01"
	rdkcloudMAC := "AA:BB:CC:DD:EE:02"
	logTime := time.Now()
	logTimeText := logTime.UTC().Format("01/02/2006 15:04:05")
	stbRule := createTestFirmwareRuleWithMAC("report-stb", "Report STB", "stb", stbMAC)
	rdkcloudRule := createTestFirmwareRuleWithMAC("report-rdkcloud", "Report RDKCloud", "rdkcloud", rdkcloudMAC)
	xshared.SetOneInDao(db.TABLE_FIRMWARE_RULES, stbRule.ID, stbRule)
	xshared.SetOneInDao(db.TABLE_FIRMWARE_RULES, rdkcloudRule.ID, rdkcloudRule)
	assert.NoError(t, xestb.SetLastConfigLog(db.GetDefaultTenantId(), stbMAC, &xestb.ConfigChangeLog{
		Input: &xestb.ConvertedContext{EstbMac: stbMAC, RawTime: logTimeText, RawTimeZone: "UTC"},
	}))
	assert.NoError(t, xestb.SetLastConfigLog(db.GetDefaultTenantId(), rdkcloudMAC, &xestb.ConfigChangeLog{
		Input: &xestb.ConvertedContext{EstbMac: rdkcloudMAC, RawTime: logTimeText, RawTimeZone: "UTC"},
	}))

	requestReport := func(applicationType string, ids []string) [][]string {
		body, err := json.Marshal(ids)
		assert.NoError(t, err)
		recorder := httptest.NewRecorder()
		xw := xwhttp.NewXResponseWriter(recorder)
		xw.SetBody(string(body))
		req := httptest.NewRequest(http.MethodPost, "/xconfAdminService/reportpage?applicationType="+applicationType, nil)
		req.AddCookie(&http.Cookie{Name: "applicationType", Value: applicationType})
		PostFirmwareRuleReportPageHandler(xw, req)
		assert.Equal(t, http.StatusOK, recorder.Code)
		workbook, err := excelize.OpenReader(bytes.NewReader(recorder.Body.Bytes()))
		assert.NoError(t, err)
		return workbook.GetRows("Sheet1")
	}

	foreignOnlyRows := requestReport("stb", []string{rdkcloudRule.ID})
	assert.Len(t, foreignOnlyRows, 1, "foreign rule must not contribute a data row")

	mixedRows := requestReport("stb", []string{stbRule.ID, rdkcloudRule.ID})
	assert.Len(t, mixedRows, 2, "mixed report must contain only the authorized rule row")
	assert.Contains(t, mixedRows[1], stbMAC)
	assert.NotContains(t, mixedRows[1], rdkcloudMAC)

	rdkcloudRows := requestReport("rdkcloud", []string{stbRule.ID, rdkcloudRule.ID})
	assert.Len(t, rdkcloudRows, 2, "rdkcloud report must contain only the authorized rule row")
	assert.Contains(t, rdkcloudRows[1], rdkcloudMAC)
	assert.NotContains(t, rdkcloudRows[1], stbMAC)
}

func TestPostFirmwareRuleReportPageHandler_SuccessEmptyRules(t *testing.T) {
	// empty list -> should still 200 with headers after writing empty report
	rr, xw := makeFirmwareReportXW([]string{})
	r := httptest.NewRequest(http.MethodPost, "/firmware/report", nil)
	PostFirmwareRuleReportPageHandler(xw, r)
	// expect OK
	assert.Equal(t, http.StatusOK, rr.Code)
	// check header presence
	assert.Equal(t, "attachment; filename=filename=report.xls", rr.Header().Get("Content-Disposition"))
	assert.Equal(t, "application/vnd.ms-excel", rr.Header().Get("Content-Type"))
}
