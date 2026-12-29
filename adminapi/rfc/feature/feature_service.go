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
	"fmt"
	"net/http"
	"sort"
	"strings"

	xhttp "github.com/rdkcentral/xconfadmin/http"

	xcommon "github.com/rdkcentral/xconfadmin/common"
	xrfc "github.com/rdkcentral/xconfadmin/shared/rfc"

	xwcommon "github.com/rdkcentral/xconfwebconfig/common"
	xwrfc "github.com/rdkcentral/xconfwebconfig/shared/rfc"

	"github.com/google/uuid"
)

func GetAllFeature(tenantId string) []*xwrfc.Feature {
	featureList := xwrfc.GetFeatureList(tenantId)
	if featureList == nil {
		featureList = make([]*xwrfc.Feature, 0)
	}
	return featureList
}

func GetFeatureById(tenantId string, id string) *xwrfc.Feature {
	return xwrfc.GetOneFeature(tenantId, id)
}

func GetFeatureEntityById(tenantId string, id string) *xwrfc.FeatureEntity {
	feature := xwrfc.GetOneFeature(tenantId, id)
	return feature.CreateFeatureEntity()
}

func PutFeature(tenantId string, feature *xwrfc.Feature) (*xwrfc.Feature, error) {
	return xrfc.SetOneFeature(tenantId, feature)
}

func FeaturePost(tenantId string, feature *xwrfc.Feature) (*xwrfc.Feature, error) {
	if feature.ID == "" {
		feature.ID = uuid.New().String()
	}
	return xrfc.SetOneFeature(tenantId, feature)
}

func GetFeatureFiltered(searchContext map[string]string) []*xwrfc.Feature {
	featureList := xrfc.GetFilteredFeatureList(searchContext)
	if featureList == nil {
		featureList = make([]*xwrfc.Feature, 0)
	}
	return featureList
}

func DeleteFeatureById(tenantId string, id string) {
	xrfc.DeleteOneFeature(tenantId, id)
}

func IsFeatureUsedInFeatureRule(tenantId string, id string) (bool, string) {
	featureRules := xwrfc.GetFeatureRuleList(tenantId)
	for _, featureRule := range featureRules {
		for _, featureId := range featureRule.FeatureIds {
			if featureId == id {
				return true, featureRule.Name
			}
		}
	}
	return false, ""
}

func GetFeaturesByApplicationTypeSorted(tenantId string, applicationType string) []*xwrfc.Feature {
	contextMap := map[string]string{xwcommon.APPLICATION_TYPE: applicationType, xwcommon.TENANT_ID: tenantId}
	featureList := xrfc.GetFilteredFeatureList(contextMap)
	if featureList == nil {
		featureList = make([]*xwrfc.Feature, 0)
	}
	sort.SliceStable(featureList, func(i, j int) bool {
		return strings.Compare(strings.ToLower(featureList[i].Name), strings.ToLower(featureList[j].Name)) < 0
	})
	return featureList
}

func GetFeatureEntityListByApplicationTypeSorted(tenantId string, applicationType string) []*xwrfc.FeatureEntity {
	contextMap := map[string]string{xwcommon.APPLICATION_TYPE: applicationType, xwcommon.TENANT_ID: tenantId}
	featureEntityList := xrfc.GetFilteredFeatureEntityList(contextMap)
	if featureEntityList == nil {
		featureEntityList = make([]*xwrfc.FeatureEntity, 0)
	}
	sort.SliceStable(featureEntityList, func(i, j int) bool {
		return strings.Compare(strings.ToLower(featureEntityList[i].Name), strings.ToLower(featureEntityList[j].Name)) < 0
	})
	return featureEntityList
}

func GetFeaturesByIdList(tenantId string, featureIdList []string) []*xwrfc.Feature {
	features := []*xwrfc.Feature{}
	for _, featureId := range featureIdList {
		feature := GetFeatureById(tenantId, featureId)
		if feature != nil {
			features = append(features, feature)
		}
	}
	return features
}

func ImportFeatureEntities(tenantId string, featureEntityList []*xwrfc.FeatureEntity, overwrite bool, applicationType string) map[string]xhttp.EntityMessage {
	entitiesMap := map[string]xhttp.EntityMessage{}
	var err error
	for _, featureEntity := range featureEntityList {
		feature := featureEntity.CreateFeature()
		if overwrite {
			err = UpdateEntity(tenantId, feature, applicationType)
		} else {
			err = CreateEntity(tenantId, feature, applicationType)
		}
		if err != nil {
			entityMessage := xhttp.EntityMessage{
				Status:  xcommon.ENTITY_STATUS_FAILURE,
				Message: err.Error(),
			}
			entitiesMap[feature.ID] = entityMessage
		} else {
			entityMessage := xhttp.EntityMessage{
				Status:  xcommon.ENTITY_STATUS_SUCCESS,
				Message: feature.ID,
			}
			entitiesMap[feature.ID] = entityMessage
		}
	}
	return entitiesMap
}

func CreateEntity(tenantId string, feature *xwrfc.Feature, applicationType string) error {
	if feature.ID == "" {
		feature.ID = uuid.New().String()
	} else {
		doesFeatureExist, appType := xrfc.DoesFeatureExistInSomeApplicationType(tenantId, feature.ID)
		if doesFeatureExist && feature.ApplicationType != appType {
			return xwcommon.NewRemoteErrorAS(http.StatusConflict, fmt.Sprintf("Entity with id: %s already exists in %s", feature.ID, appType))
		}
		if doesFeatureExist && applicationType == appType {
			return xwcommon.NewRemoteErrorAS(http.StatusConflict, fmt.Sprintf("Entity with id: %s already exists", feature.ID))
		}
		if feature.ApplicationType == "" {
			feature.ApplicationType = applicationType
		}
	}
	if feature.ApplicationType != applicationType {
		return xwcommon.NewRemoteErrorAS(http.StatusConflict, fmt.Sprintf("Entity with id: %s applicationType doesn't match", feature.ID))
	}
	// TODO add call to permissionService for validateWrite
	isValid, errorMsg := xrfc.IsValidFeature(tenantId, feature)
	if !isValid {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, errorMsg)
	}
	doesFeatureInstanceExist := xrfc.DoesFeatureNameExistForAnotherIdForApplicationType(tenantId, feature, applicationType)
	if doesFeatureInstanceExist {
		return xwcommon.NewRemoteErrorAS(http.StatusConflict, fmt.Sprintf("Feature with such featureInstance already exists: %s", feature.FeatureName))
	}
	feature, err := FeaturePost(tenantId, feature)
	if err != nil {
		return err
	}
	return nil
}

func UpdateEntity(tenantId string, feature *xwrfc.Feature, applicationType string) error {
	if feature.ID == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Entity id is empty")
	}
	doesFeatureExist, appType := xrfc.DoesFeatureExistInSomeApplicationType(tenantId, feature.ID)
	if !doesFeatureExist || applicationType != appType {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("Entity with id: %s does not exist", feature.ID))
	}
	if doesFeatureExist && feature.ApplicationType != appType {
		return xwcommon.NewRemoteErrorAS(http.StatusConflict, fmt.Sprintf("Entity with id: %s already exists in %s", feature.ID, appType))
	}
	if feature.ApplicationType == "" {
		feature.ApplicationType = applicationType
	}
	// TODO add call to permissionService for validateWrite
	isValid, errorMsg := xrfc.IsValidFeature(tenantId, feature)
	if !isValid {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, errorMsg)
	}
	doesFeatureInstanceExist := xrfc.DoesFeatureNameExistForAnotherIdForApplicationType(tenantId, feature, applicationType)
	if doesFeatureInstanceExist {
		return xwcommon.NewRemoteErrorAS(http.StatusConflict, fmt.Sprintf("Feature with such featureInstance already exists: %s", feature.FeatureName))
	}
	feature, err := PutFeature(tenantId, feature)
	if err != nil {
		return err
	}
	return nil
}

func GetFeaturesWithPageNumbers(features []*xwrfc.Feature, pageNumber int, pageSize int) []*xwrfc.Feature {
	sort.SliceStable(features, func(i, j int) bool {
		return strings.Compare(strings.ToLower(features[i].Name), strings.ToLower(features[j].Name)) < 0
	})
	featurePageList := make([]*xwrfc.Feature, 0)
	startIndex := pageNumber*pageSize - pageSize
	if pageNumber < 1 || startIndex > len(features) {
		return featurePageList
	}
	lastIndex := len(features)
	if pageNumber*pageSize < len(features) {
		lastIndex = pageNumber * pageSize
	}
	featurePageList = features[startIndex:lastIndex]
	return featurePageList
}

func DoesFeatureInstanceExistForAnotherId(tenantId string, feature *xwrfc.Feature) bool {
	all := GetAllFeature(tenantId)
	for _, feature := range all {
		if feature.ID != feature.ID && feature.ApplicationType == feature.ApplicationType && feature.FeatureName == feature.FeatureName {
			return true
		}
	}
	return false
}

func DoesFeatureExist(tenantId string, id string) bool {
	if id == "" {
		return false
	}
	feature := xwrfc.GetOneFeature(tenantId, id)
	return feature != nil
}
