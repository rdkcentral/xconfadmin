/**
 * Copyright 2025 Comcast Cable Communications Management, LLC
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 * http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 *
 * SPDX-License-Identifier: Apache-2.0
 */
package feature

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	xwutil "github.com/rdkcentral/xconfadmin/util"
	log "github.com/sirupsen/logrus"

	xcommon "github.com/rdkcentral/xconfadmin/common"
	xrfc "github.com/rdkcentral/xconfadmin/shared/rfc"

	xwcommon "github.com/rdkcentral/xconfwebconfig/common"
	xwrfc "github.com/rdkcentral/xconfwebconfig/shared/rfc"
	"github.com/rdkcentral/xconfwebconfig/util"

	"github.com/rdkcentral/xconfadmin/adminapi/auth"

	xhttp "github.com/rdkcentral/xconfadmin/http"

	xwhttp "github.com/rdkcentral/xconfwebconfig/http"

	"github.com/gorilla/mux"
	xwdataapi "github.com/rdkcentral/xconfwebconfig/dataapi"
)

func GetFeaturesHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanRead(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	tenantId := xhttp.GetTenantId(r)
	_, isExport := r.URL.Query()["export"]
	if isExport {
		featureEntityList := GetFeatureEntityListByApplicationTypeSorted(tenantId, applicationType)
		filename := fmt.Sprintf("%s_%s", xcommon.ExportFileNames_ALL_FEATURES, applicationType)
		header := xhttp.CreateContentDispositionHeader(filename)
		response, _ := util.XConfJSONMarshal(featureEntityList, true)
		xwhttp.WriteXconfResponseWithHeaders(w, header, http.StatusOK, []byte(response))
	} else {
		features := GetFeaturesByApplicationTypeSorted(tenantId, applicationType)
		response, _ := util.XConfJSONMarshal(features, true)
		xwhttp.WriteXconfResponse(w, http.StatusOK, []byte(response))
	}
}

func GetFeatureByIdHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanRead(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	id := mux.Vars(r)[xwcommon.ID]
	if id == "" {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, "Id is blank")
		return
	}

	tenantId := xhttp.GetTenantId(r)
	_, isExport := r.URL.Query()["export"]
	if isExport {
		featureEntity := GetFeatureEntityById(tenantId, id)
		if featureEntity == nil {
			xhttp.WriteAdminErrorResponse(w, http.StatusNotFound, fmt.Sprintf("Entity with id: %s does not exist", id))
			return
		}
		if applicationType != featureEntity.ApplicationType {
			xhttp.WriteAdminErrorResponse(w, http.StatusNotFound, fmt.Sprintf("Entity with id: %s aplicationType does not match", id))
			return
		}
		filename := fmt.Sprintf("%s%s_%s", xcommon.ExportFileNames_FEATURE, featureEntity.ID, applicationType)
		header := xhttp.CreateContentDispositionHeader(filename)
		featureEntityList := []*xwrfc.FeatureEntity{featureEntity}
		response, _ := util.XConfJSONMarshal(featureEntityList, true)
		xwhttp.WriteXconfResponseWithHeaders(w, header, http.StatusOK, []byte(response))
	} else {
		feature := GetFeatureById(tenantId, id)
		if feature == nil {
			xhttp.WriteAdminErrorResponse(w, http.StatusNotFound, fmt.Sprintf("Entity with id: %s does not exist", id))
			return
		}
		if applicationType != feature.ApplicationType {
			xhttp.WriteAdminErrorResponse(w, http.StatusNotFound, fmt.Sprintf("Entity with id: %s aplicationType does not match", id))
			return
		}
		response, _ := util.XConfJSONMarshal(feature, true)
		xwhttp.WriteXconfResponse(w, http.StatusOK, []byte(response))
	}
}

func DeleteFeatureByIdHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanWrite(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	id := mux.Vars(r)[xwcommon.ID]
	if id == "" {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, "Id is blank")
		return
	}

	tenantId := xhttp.GetTenantId(r)
	if !xrfc.DoesFeatureExistWithApplicationType(tenantId, id, applicationType) {
		xhttp.WriteAdminErrorResponse(w, http.StatusNotFound, fmt.Sprintf("Entity with id: %s does not exist", id))
		return
	}
	isFeatureUsed, featureName := IsFeatureUsedInFeatureRule(tenantId, id)
	if isFeatureUsed {
		xhttp.WriteAdminErrorResponse(w, http.StatusConflict, fmt.Sprintf("This Feature linked to FeatureRule with name: %s", featureName))
		return
	}
	DeleteFeatureById(tenantId, id)
	xwhttp.WriteXconfResponse(w, http.StatusNoContent, []byte(""))
}

func PutFeatureEntitiesHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanWrite(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, "responsewriter cast error")
		return
	}
	body := xw.Body()
	var featureEntityList []*xwrfc.FeatureEntity
	err = json.Unmarshal([]byte(body), &featureEntityList)
	if err != nil {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, err.Error())
		return
	}

	tenantId := xhttp.GetTenantId(r)
	entitiesMap := ImportFeatureEntities(tenantId, featureEntityList, true, applicationType)
	response, _ := util.XConfJSONMarshal(entitiesMap, true)
	xwhttp.WriteXconfResponse(w, http.StatusOK, []byte(response))
}

func PostFeatureEntitiesHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanWrite(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, "responsewriter cast error")
		return
	}
	body := xw.Body()
	var featureEntityList []*xwrfc.FeatureEntity
	err = json.Unmarshal([]byte(body), &featureEntityList)
	if err != nil {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, err.Error())
		return
	}

	tenantId := xhttp.GetTenantId(r)
	entitiesMap := ImportFeatureEntities(tenantId, featureEntityList, false, applicationType)
	response, _ := util.XConfJSONMarshal(entitiesMap, true)
	xwhttp.WriteXconfResponse(w, http.StatusOK, []byte(response))
}

func PostFeatureHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanWrite(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, "responsewriter cast error")
		return
	}
	body := xw.Body()
	var featureEntity *xwrfc.FeatureEntity
	err = json.Unmarshal([]byte(body), &featureEntity)
	if err != nil {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, err.Error())
		return
	}
	tenantId := xhttp.GetTenantId(r)
	feature := featureEntity.CreateFeature()

	if xrfc.DoesFeatureExist(tenantId, feature.ID) {
		xhttp.WriteAdminErrorResponse(w, http.StatusConflict, fmt.Sprintf("Entity with id: %s already exists", feature.ID))
		return
	}
	if feature.ApplicationType != applicationType {
		xhttp.WriteAdminErrorResponse(w, http.StatusConflict, fmt.Sprintf("Entity with id: %s applicationType doesn't match", feature.ID))
		return
	}
	isValid, errorMsg := xrfc.IsValidFeature(tenantId, feature)
	if !isValid {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, errorMsg)
		return
	}
	doesFeatureInstanceExist := xrfc.DoesFeatureNameExistForAnotherIdForApplicationType(tenantId, feature, applicationType)
	if doesFeatureInstanceExist {
		xhttp.WriteAdminErrorResponse(w, http.StatusConflict, fmt.Sprintf("Feature with such featureInstance already exists: %s", feature.FeatureName))
		return
	}
	feature, err = FeaturePost(tenantId, feature)
	if err != nil {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}
	response, _ := util.XConfJSONMarshal(feature, true)
	xwhttp.WriteXconfResponse(w, http.StatusCreated, []byte(response))
}

func PutFeatureHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanWrite(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, "responsewriter cast error")
		return
	}
	body := xw.Body()
	var featureEntity *xwrfc.FeatureEntity
	err = json.Unmarshal([]byte(body), &featureEntity)
	if err != nil {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, err.Error())
		return
	}

	tenantId := xhttp.GetTenantId(r)
	feature := featureEntity.CreateFeature()
	if feature.ID == "" {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, "Entity id is empty")
		return
	}

	if !xrfc.DoesFeatureExistWithApplicationType(tenantId, feature.ID, applicationType) {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, fmt.Sprintf("Entity with id: %s does not exist", feature.ID))
		return
	}
	if feature.ApplicationType != applicationType {
		xhttp.WriteAdminErrorResponse(w, http.StatusConflict, fmt.Sprintf("Entity with id: %s applicationType doesn't match", feature.ID))
		return
	}
	isValid, errorMsg := xrfc.IsValidFeature(tenantId, feature)
	if !isValid {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, errorMsg)
		return
	}
	doesFeatureInstanceExist := xrfc.DoesFeatureNameExistForAnotherIdForApplicationType(tenantId, feature, applicationType)
	if doesFeatureInstanceExist {
		xhttp.WriteAdminErrorResponse(w, http.StatusConflict, fmt.Sprintf("Feature with such featureInstance already exists: %s", feature.FeatureName))
		return
	}
	feature, err = PutFeature(tenantId, feature)
	if err != nil {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, err.Error())
		return
	}
	response, _ := util.XConfJSONMarshal(feature, true)
	xwhttp.WriteXconfResponse(w, http.StatusOK, []byte(response))
}

func GetFeaturesFilteredHandler(w http.ResponseWriter, r *http.Request) {
	applicationType, err := auth.CanRead(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	var pageSize int
	var pageNumber int
	queryParams := map[string]string{}
	xwutil.AddQueryParamsToContextMap(r, queryParams)
	if len(queryParams) <= 0 {
		xwhttp.WriteXconfResponse(w, http.StatusBadRequest, []byte(""))
		return
	}
	pageSize, err1 := strconv.Atoi(queryParams["pageSize"])
	pageNumber, err2 := strconv.Atoi(queryParams["pageNumber"])
	if err1 != nil || err2 != nil || pageSize < 0 {
		xwhttp.WriteXconfResponse(w, http.StatusBadRequest, []byte(""))
		return
	}
	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, "responsewriter cast error")
		return
	}
	body := xw.Body()
	contextMap := make(map[string]string)
	if body != "" {
		err := json.Unmarshal([]byte(body), &contextMap)
		if err != nil {
			xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	contextMap[xwcommon.APPLICATION_TYPE] = applicationType
	contextMap[xwcommon.TENANT_ID] = xhttp.GetTenantId(r)

	features := GetFeatureFiltered(contextMap)
	sort.SliceStable(features, func(i, j int) bool {
		return strings.Compare(strings.ToLower(features[i].ID), strings.ToLower(features[j].ID)) < 0
	})
	featuresPerPage := GetFeaturesWithPageNumbers(features, pageNumber, pageSize)
	response, _ := util.XConfJSONMarshal(featuresPerPage, true)
	featureSizeHeader := xhttp.CreateNumberOfItemsHttpHeaders(len(features))
	xwhttp.WriteXconfResponseWithHeaders(w, featureSizeHeader, http.StatusOK, []byte(response))
}

func GetFeaturesByIdListHandler(w http.ResponseWriter, r *http.Request) {
	_, err := auth.CanRead(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}

	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, "responsewriter cast error")
		return
	}
	var featureIdList []string
	if err := json.Unmarshal([]byte(xw.Body()), &featureIdList); err != nil {
		response := "Unable to extract featureIds from json file:" + err.Error()
		xhttp.WriteAdminErrorResponse(w, http.StatusBadRequest, response)
		return
	}

	tenantId := xhttp.GetTenantId(r)
	features := GetFeaturesByIdList(tenantId, featureIdList)
	response, _ := util.JSONMarshal(features)
	xwhttp.WriteXconfResponse(w, http.StatusOK, response)
}

func GetXconfConnector() *xhttp.XconfConnector {
	return xhttp.WebConfServer.XconfConnector
}

func GetPreprocessedFeaturesHandler(w http.ResponseWriter, r *http.Request) {
	_, err := auth.CanRead(r, auth.DCM_ENTITY)
	if err != nil {
		xhttp.AdminError(w, err)
		return
	}
	xw, ok := w.(*xwhttp.XResponseWriter)
	if !ok {
		xhttp.WriteAdminErrorResponse(w, http.StatusInternalServerError, "responsewriter cast error")
		return
	}

	fields := xw.Audit()
	params := mux.Vars(r)
	mac := params["mac"]
	estbMac := strings.ToUpper(mac)
	contextMap := make(map[string]string)
	if estbMac != "" {
		normalizedEstbMac, err := util.MacAddrComplexFormat(estbMac)
		if err == nil {
			contextMap[xcommon.ESTB_MAC_ADDRESS] = normalizedEstbMac
		} else {
			xhttp.WriteXconfResponse(w, http.StatusBadRequest, []byte("invalid MAC address format"))
			return
		}
	}

	preprocessedData := xwdataapi.GetPreprocessedRfcData(xhttp.WebConfServer.XW_XconfServer, contextMap, fields)

	featureControl := &xwrfc.FeatureControl{}

	if preprocessedData == nil || len(preprocessedData.RfcHash) == 0 {
		log.WithFields(fields).Infof("No preprocessed featureControl data found")
		xhttp.WriteXconfResponse(w, http.StatusNotFound, []byte("No preprocessed featureControl data found"))
		return
	}

	preprocessedRulesEngineResponse := xwdataapi.GetPreprocessedRfcRulesEngineResponse(preprocessedData.RfcRulesEngineHash, fields)
	if preprocessedData.RfcPostProcessingHash != "" {
		preprocessedPostProcessingResponse := xwdataapi.GetPreprocessedRfcPostProcessResponse(preprocessedData.RfcPostProcessingHash, fields)
		if preprocessedPostProcessingResponse != nil {
			featureControl.FeatureResponses = append(featureControl.FeatureResponses, *preprocessedPostProcessingResponse...)
		}
	}

	if preprocessedRulesEngineResponse != nil {
		preprocessedResponseList := make([]xwrfc.FeatureResponse, 0, len(*preprocessedRulesEngineResponse))
		preprocessedResponseList = append(preprocessedResponseList, *preprocessedRulesEngineResponse...)
		featureControl.FeatureResponses = preprocessedResponseList
	}

	featureControlMap := map[string]*xwrfc.FeatureControl{
		"featureControl": featureControl,
	}
	response, _ := util.XConfJSONMarshal(featureControlMap, true)
	xwhttp.WriteXconfResponse(w, http.StatusOK, []byte(response))
}
