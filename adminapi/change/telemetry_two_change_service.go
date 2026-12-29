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
package change

import (
	"fmt"
	"net/http"
	"sort"

	xwcommon "github.com/rdkcentral/xconfwebconfig/common"

	"github.com/rdkcentral/xconfadmin/adminapi/auth"
	xcommon "github.com/rdkcentral/xconfadmin/common"
	xhttp "github.com/rdkcentral/xconfadmin/http"
	xshared "github.com/rdkcentral/xconfadmin/shared"
	xchange "github.com/rdkcentral/xconfadmin/shared/change"
	xutil "github.com/rdkcentral/xconfadmin/util"

	xwhttp "github.com/rdkcentral/xconfwebconfig/http"
	xwchange "github.com/rdkcentral/xconfwebconfig/shared/change"
	"github.com/rdkcentral/xconfwebconfig/shared/logupload"
	xwutil "github.com/rdkcentral/xconfwebconfig/util"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

func GetTelemetryTwoChangeEntityIds(tenantId string, applicationType string) []string {
	ids := []string{}
	changeList := xchange.GetAllTelemetryTwoChangeList(tenantId)
	for _, change := range changeList {
		if xshared.ApplicationTypeEquals(applicationType, change.ApplicationType) {
			ids = append(ids, change.EntityID)
		}
	}
	return ids
}

func GetTelemetryTwoChangesByEntityId(tenantId string, entityId string) []*xwchange.TelemetryTwoChange {
	result := []*xwchange.TelemetryTwoChange{}
	changes := xchange.GetAllTelemetryTwoChangeList(tenantId)
	for _, change := range changes {
		if change.EntityID == entityId {
			result = append(result, change)
		}
	}
	return result
}

func GetTelemetryTwoChangesByIds(tenantId string, changeIds []string) []*xwchange.TelemetryTwoChange {
	result := []*xwchange.TelemetryTwoChange{}
	for _, changeId := range changeIds {
		change := xchange.GetOneTelemetryTwoChange(tenantId, changeId)
		if change != nil {
			result = append(result, change)
		}
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Updated < result[j].Updated
	})

	return result
}

func GetTelemetryTwoChangesByContext(searchContext map[string]string) []*xwchange.TelemetryTwoChange {
	filteredChanges := []*xwchange.TelemetryTwoChange{}
	tenantId := searchContext[xwcommon.TENANT_ID]
	changes := xchange.GetAllTelemetryTwoChangeList(tenantId)
	for _, change := range changes {
		if applicationType, ok := xutil.FindEntryInContext(searchContext, xwcommon.APPLICATION_TYPE, false); ok {
			if change.ApplicationType != applicationType {
				continue
			}
		}
		if author, ok := xutil.FindEntryInContext(searchContext, xcommon.AUTHOR, false); ok {
			if !xutil.ContainsIgnoreCase(change.Author, author) {
				continue
			}
		}
		if name, ok := xutil.FindEntryInContext(searchContext, xcommon.ENTITY, false); ok {
			var profileName string
			if change.NewEntity != nil {
				profileName = change.NewEntity.Name
			} else if change.OldEntity != nil {
				profileName = change.OldEntity.Name
			}
			if !xutil.ContainsIgnoreCase(profileName, name) {
				continue
			}
		}
		filteredChanges = append(filteredChanges, change)
	}
	return filteredChanges
}

func GetApprovedTelemetryTwoChangesByContext(searchContext map[string]string) []*xwchange.ApprovedTelemetryTwoChange {
	filteredChanges := []*xwchange.ApprovedTelemetryTwoChange{}
	tenantId := searchContext[xwcommon.TENANT_ID]
	changes := xchange.GetAllApprovedTelemetryTwoChangeList(tenantId)
	for _, change := range changes {
		if applicationType, ok := xutil.FindEntryInContext(searchContext, xwcommon.APPLICATION_TYPE, false); ok {
			if change.ApplicationType != applicationType {
				continue
			}
		}
		if author, ok := xutil.FindEntryInContext(searchContext, xcommon.AUTHOR, false); ok {
			if !xutil.ContainsIgnoreCase(change.Author, author) {
				continue
			}
		}
		if name, ok := xutil.FindEntryInContext(searchContext, xcommon.ENTITY, false); ok {
			var profileName string
			if change.NewEntity != nil {
				profileName = change.NewEntity.Name
			} else if change.OldEntity != nil {
				profileName = change.OldEntity.Name
			}
			if !xutil.ContainsIgnoreCase(profileName, name) {
				continue
			}
		}
		filteredChanges = append(filteredChanges, change)
	}
	return filteredChanges
}

func ApproveTelemetryTwoChange(r *http.Request, changeId string) (*xwchange.ApprovedTelemetryTwoChange, error) {
	tenantId := xhttp.GetTenantId(r)
	change := xchange.GetOneTelemetryTwoChange(tenantId, changeId)
	if change == nil {
		return nil, xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("Entity with id  %s does not exist", changeId))
	}
	if err := validateChangeApplicationType(r, change.ApplicationType); err != nil {
		return nil, err
	}

	if change.Operation == xchange.Create {
		if _, err := CreateTelemetryTwoProfile(r, change.NewEntity); err != nil {
			return nil, err
		}

		approvedChange, err := SaveToApprovedApprovedTelemetryTwoChange(r, change)
		if err != nil {
			return nil, err
		}

		if err := DeleteTelemetryTwoChange(r, tenantId, changeId); err != nil {
			return nil, err
		}

		return approvedChange, nil
	}

	approvedChange, err := updateDeleteEntityTelemetryTwoChange(r, change)
	if err != nil {
		return nil, err
	}

	return approvedChange, nil
}

func ApproveTelemetryTwoChanges(r *http.Request, changeIds []string) map[string]string {
	errorMessages := make(map[string]string)
	mergedUpdateChangesByEntityId := make(map[string]*logupload.TelemetryTwoProfile)
	entityToByCancelChange := []string{}
	tenantId := xhttp.GetTenantId(r)
	changesToApprove := GetTelemetryTwoChangesByIds(tenantId, changeIds)
	for _, change := range changesToApprove {
		if err := validateChangeApplicationType(r, change.ApplicationType); err != nil {
			errorMessages[change.ID] = err.Error()
			continue
		}
		var err error
		switch {
		case xchange.Create == change.Operation:
			_, err = CreateTelemetryTwoProfile(r, change.NewEntity)
		case xchange.Update == change.Operation:
			var mergeResult *logupload.TelemetryTwoProfile
			mergeResult, err = applyUpdateTelemetryTwoChange(mergedUpdateChangesByEntityId[change.EntityID], change)
			if err == nil {
				mergedUpdateChangesByEntityId[mergeResult.ID] = mergeResult
				_, err = UpdateTelemetryTwoProfile(r, mergeResult)
			}
		case xchange.Delete == change.Operation:
			err = DeleteTelemetryTwoProfile(r, change.OldEntity.ID)
		}
		if err == nil {
			entityToByCancelChange = append(entityToByCancelChange, change.EntityID)
			saveToApprovedAndCleanUpTelemetryTwoChange(r, change)
		} else {
			errorMessages[change.ID] = err.Error()
		}
	}

	ids := make([]string, 0, len(errorMessages))
	for k := range errorMessages {
		ids = append(ids, k)
	}
	if err := cancelApprovedTelemetryTwoChangesByEntityId(r, entityToByCancelChange, ids); err != nil {
		log.Errorf("Failed to cancel approved changes (%v): %v", entityToByCancelChange, err)
	}
	if len(errorMessages) > 0 {
		log.Errorf("Approving Error: %v", errorMessages)
	}

	return errorMessages
}

func SaveToApprovedApprovedTelemetryTwoChange(r *http.Request, change *xwchange.TelemetryTwoChange) (*xwchange.ApprovedTelemetryTwoChange, error) {
	approvedChange := xchange.NewApprovedTelemetryTwoChange(change)

	if err := beforeSavingApprovedTelemetryTwoChange(r, approvedChange); err != nil {
		return nil, err
	}

	tenantId := xhttp.GetTenantId(r)
	if err := xchange.SetOneApprovedTelemetryTwoChange(tenantId, approvedChange); err != nil {
		return nil, err
	}

	return approvedChange, nil
}

func DeleteTelemetryTwoChange(r *http.Request, tenantId string, changeId string) error {
	change := xchange.GetOneTelemetryTwoChange(tenantId, changeId)
	if change == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("TelemetryTwoChange with %s id does not exist", changeId))
	}
	if err := validateChangeApplicationType(r, change.ApplicationType); err != nil {
		return err
	}
	if err := beforeDeleteTelemetryTwoChange(tenantId, changeId); err != nil {
		return err
	}
	if err := xchange.DeleteOneTelemetryTwoChange(tenantId, changeId); err != nil {
		return xwcommon.NewRemoteErrorAS(http.StatusInternalServerError, err.Error())
	}
	return nil
}

func DeleteApprovedTelemetryTwoChange(r *http.Request, tenantId string, changeId string) error {
	approvedChange := xchange.GetOneApprovedTelemetryTwoChange(tenantId, changeId)
	if approvedChange == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("ApprovedTelemetryTwoChange with %s id does not exist", changeId))
	}
	if err := validateChangeApplicationType(r, approvedChange.ApplicationType); err != nil {
		return err
	}
	if err := beforeDeleteApprovedTelemetryTwoChange(tenantId, changeId); err != nil {
		return err
	}
	if err := xchange.DeleteOneApprovedTelemetryTwoChange(tenantId, changeId); err != nil {
		return err
	}
	return nil
}

func RevertTelemetryTwoChange(r *http.Request, approvedId string) *xwhttp.ResponseEntity {
	tenantId := xhttp.GetTenantId(r)
	approvedChange := xchange.GetOneApprovedTelemetryTwoChange(tenantId, approvedId)
	if approvedChange == nil {
		return xwhttp.NewResponseEntity(http.StatusNotFound, fmt.Errorf("ApprovedTelemetryTwoChange with %s id does not exist", approvedId), nil)
	}
	if err := validateChangeApplicationType(r, approvedChange.ApplicationType); err != nil {
		return xwhttp.NewResponseEntity(http.StatusBadRequest, err, nil)
	}

	if approvedChange.Operation == xchange.Delete {
		revertDeleteApprovedTelemetryTwoChange(r, approvedChange)
	} else {
		revertCreateOrUpdateApprovedTelemetryTwoChange(r, approvedChange)
	}

	userName := auth.GetUserNameOrUnknown(r)
	log.Infof("Change has been reverted by %s: %v", userName, approvedChange)
	return xwhttp.NewResponseEntity(http.StatusOK, nil, nil)
}

func RevertTelemetryTwoChanges(r *http.Request, approvedIds []string) map[string]string {
	errorMessages := make(map[string]string)
	changesToRevert := make([]xwchange.ApprovedTelemetryTwoChange, 0, len(approvedIds))
	tenantId := xhttp.GetTenantId(r)
	for _, approvedId := range approvedIds {
		approvedChange := xchange.GetOneApprovedTelemetryTwoChange(tenantId, approvedId)
		if approvedChange != nil {
			changesToRevert = append(changesToRevert, *approvedChange)
		}
	}
	sort.Slice(changesToRevert, func(i, j int) bool {
		return changesToRevert[i].Updated < changesToRevert[j].Updated
	})

	for _, approvedChange := range changesToRevert {
		res := RevertTelemetryTwoChange(r, approvedChange.ID)
		if res.Status != http.StatusOK {
			errorMessages[approvedChange.ID] = res.Error.Error()
		}
	}

	if len(errorMessages) > 0 {
		log.Errorf("Reverting Error: %v", errorMessages)
	}

	return errorMessages
}

func GeneratePageTelemetryTwoChanges(list []*xwchange.TelemetryTwoChange, page int, pageSize int) (result []*xwchange.TelemetryTwoChange) {
	sort.Slice(list, func(i, j int) bool {
		return list[j].Updated < list[i].Updated
	})

	length := len(list)
	startIndex := page*pageSize - pageSize
	if page < 1 || startIndex > length || pageSize < 1 {
		return result
	}
	lastIndex := length
	if page*pageSize < length {
		lastIndex = page * pageSize
	}
	return list[startIndex:lastIndex]
}

func GeneratePageApprovedTelemetryTwoChanges(list []*xwchange.ApprovedTelemetryTwoChange, page int, pageSize int) (result []*xwchange.ApprovedTelemetryTwoChange) {
	sort.Slice(list, func(i, j int) bool {
		return list[j].Updated < list[i].Updated
	})

	length := len(list)
	startIndex := page*pageSize - pageSize
	if page < 1 || startIndex > length || pageSize < 1 {
		return result
	}
	lastIndex := length
	if page*pageSize < length {
		lastIndex = page * pageSize
	}
	return list[startIndex:lastIndex]
}

func GroupTelemetryTwoChanges(changes []*xwchange.TelemetryTwoChange) map[string][]xwchange.TelemetryTwoChange {
	groupedChanges := make(map[string][]xwchange.TelemetryTwoChange)
	for _, change := range changes {
		if _, found := groupedChanges[change.EntityID]; !found {
			groupedChanges[change.EntityID] = make([]xwchange.TelemetryTwoChange, 0, 1)
		}
		groupedChanges[change.EntityID] = append(groupedChanges[change.EntityID], *change)
	}

	return groupedChanges
}

func GroupApprovedTelemetryTwoChanges(changes []*xwchange.ApprovedTelemetryTwoChange) map[string][]xwchange.ApprovedTelemetryTwoChange {
	groupedChanges := make(map[string][]xwchange.ApprovedTelemetryTwoChange)
	for _, change := range changes {
		if _, found := groupedChanges[change.EntityID]; !found {
			groupedChanges[change.EntityID] = make([]xwchange.ApprovedTelemetryTwoChange, 0, 1)
		}
		groupedChanges[change.EntityID] = append(groupedChanges[change.EntityID], *change)
	}

	return groupedChanges
}

func beforeSavingTelemetryTwoChange(r *http.Request, change *xwchange.TelemetryTwoChange) error {
	if change.ID == "" {
		change.ID = uuid.New().String()
	}
	if change.ApplicationType == "" {
		/* Todo: wait for permissionService.getWriteApplication() to be ready in Golang
		if (change != null && StringUtils.isBlank(change.getApplicationType())) {
			change.setApplicationType(permissionService.getWriteApplication());
		} */
		application, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
		if err != nil {
			return err
		}
		change.ApplicationType = application
	}
	if err := change.Validate(); err != nil {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, err.Error())
	}
	return nil
}

func beforeSavingApprovedTelemetryTwoChange(r *http.Request, approvedChange *xwchange.ApprovedTelemetryTwoChange) error {
	if approvedChange.ApprovedUser == "" {
		approvedChange.ApprovedUser = auth.GetUserNameOrUnknown(r)
	}
	if approvedChange.ID == "" {
		approvedChange.ID = uuid.New().String()
	}
	if approvedChange.ApplicationType == "" {
		application, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
		if err != nil {
			return err
		}
		approvedChange.ApplicationType = application
	}
	if err := approvedChange.Validate(); err != nil {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, err.Error())
	}
	return nil
}

func beforeDeleteTelemetryTwoChange(tenantId string, id string) error {
	if id == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Id is blank")
	}
	if change := xchange.GetOneTelemetryTwoChange(tenantId, id); change == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("TelemetryTwoChange with %s id does not exist", id))
	}
	return nil
}

func beforeDeleteApprovedTelemetryTwoChange(tenantId string, id string) error {
	if id == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Id is blank")
	}
	if change := xchange.GetOneApprovedTelemetryTwoChange(tenantId, id); change == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("ApprovedTelemetryTwoChange with %s id does not exist", id))
	}
	return nil
}

func revertDeleteApprovedTelemetryTwoChange(r *http.Request, approvedChange *xwchange.ApprovedTelemetryTwoChange) error {
	if approvedChange.OldEntity == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusInternalServerError, fmt.Sprintf("OldEntity is empty for ApprovedTelemetryTwoChange with id %s", approvedChange.ID))
	}
	if _, err := CreateTelemetryTwoProfile(r, approvedChange.OldEntity); err != nil {
		return err
	}

	tenantId := xhttp.GetTenantId(r)
	if err := DeleteApprovedTelemetryTwoChange(r, tenantId, approvedChange.ID); err != nil {
		return err
	}
	return nil
}

func revertCreateOrUpdateApprovedTelemetryTwoChange(r *http.Request, approvedChange *xwchange.ApprovedTelemetryTwoChange) error {
	tenantId := xhttp.GetTenantId(r)
	entityToRevert := logupload.GetOneTelemetryTwoProfile(tenantId, approvedChange.EntityID)
	if entityToRevert == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, fmt.Sprintf("TelemetryTwoProfile with id %s does not exist", approvedChange.EntityID))
	}

	if approvedChange.Operation == xchange.Create {
		if err := DeleteTelemetryTwoProfile(r, entityToRevert.ID); err != nil {
			return err
		}
	} else {
		if _, err := UpdateTelemetryTwoProfile(r, entityToRevert); err != nil {
			return err
		}
	}

	return DeleteApprovedTelemetryTwoChange(r, tenantId, approvedChange.ID)
}

func buildToCreateTelemetryTwoChange(newEntity *logupload.TelemetryTwoProfile, applicationType string, userName string) *xwchange.TelemetryTwoChange {
	change := xchange.NewEmptyTelemetryTwoChange()
	change.ID = uuid.New().String()
	change.EntityID = newEntity.ID
	change.EntityType = xchange.TelemetryTwoProfile
	change.ApplicationType = applicationType
	change.NewEntity = newEntity
	change.Author = userName
	change.Operation = xchange.Create
	return change
}

func buildToUpdateTelemetryTwoChange(oldEntity *logupload.TelemetryTwoProfile, newEntity *logupload.TelemetryTwoProfile, applicationType string, userName string) *xwchange.TelemetryTwoChange {
	change := xchange.NewEmptyTelemetryTwoChange()
	change.ID = uuid.New().String()
	change.EntityID = oldEntity.ID
	change.EntityType = xchange.TelemetryTwoProfile
	change.ApplicationType = applicationType
	change.OldEntity = oldEntity
	change.NewEntity = newEntity
	change.Author = userName
	change.Operation = xchange.Update
	return change
}

func buildToDeleteTelemetryTwoChange(oldEntity *logupload.TelemetryTwoProfile, applicationType string, userName string) *xwchange.TelemetryTwoChange {
	change := xchange.NewEmptyTelemetryTwoChange()
	change.ID = uuid.New().String()
	change.EntityID = oldEntity.ID
	change.EntityType = xchange.TelemetryTwoProfile
	change.ApplicationType = applicationType
	change.OldEntity = oldEntity
	change.Operation = xchange.Delete
	change.Author = userName
	return change
}

func updateDeleteEntityTelemetryTwoChange(r *http.Request, change *xwchange.TelemetryTwoChange) (*xwchange.ApprovedTelemetryTwoChange, error) {
	currentEntity := change.OldEntity
	tenantId := xhttp.GetTenantId(r)
	entityToChange := logupload.GetOneTelemetryTwoProfile(tenantId, change.EntityID)
	// in Java, equalPendingEntities(currentEntity, entityToChange) always return true
	//if (entityToChange != null && equalPendingEntities(currentEntity, entityToChange)) {
	if entityToChange != nil {
		if change.Operation == xchange.Delete {
			if err := DeleteTelemetryTwoProfile(r, currentEntity.ID); err != nil {
				return nil, err
			}
		} else {
			if _, err := UpdateTelemetryTwoProfile(r, change.NewEntity); err != nil {
				return nil, err
			}
		}
		change.ApprovedUser = auth.GetUserNameOrUnknown(r)
		approvedChange, err := SaveToApprovedApprovedTelemetryTwoChange(r, change)
		if err != nil {
			return nil, err
		}
		if err := xchange.DeleteOneTelemetryTwoChange(tenantId, change.ID); err != nil {
			return nil, err
		}
		return approvedChange, nil
	} else {
		msg := fmt.Sprintf("Change could not be approved, TelemetryTwoProfile have been already changed: TelemetryTwoChange %s - EntityID %s", change.ID, change.EntityID)
		return nil, xwcommon.NewRemoteErrorAS(http.StatusConflict, msg)
	}
}

func applyUpdateTelemetryTwoChange(mergeResult *logupload.TelemetryTwoProfile, change *xwchange.TelemetryTwoChange) (*logupload.TelemetryTwoProfile, error) {
	if mergeResult == nil {
		var err error
		if mergeResult, err = change.NewEntity.Clone(); err == nil {
			return mergeResult, nil
		} else {
			return nil, err
		}
	}
	oldProfile := change.OldEntity
	updatedProfile := change.NewEntity
	if oldProfile.Name != updatedProfile.Name {
		mergeResult.Name = updatedProfile.Name
	}
	if oldProfile.Jsonconfig != updatedProfile.Jsonconfig {
		mergeResult.Jsonconfig = updatedProfile.Jsonconfig
	}
	return mergeResult, nil
}

func saveToApprovedAndCleanUpTelemetryTwoChange(r *http.Request, change *xwchange.TelemetryTwoChange) error {
	approvedChange, err := SaveToApprovedApprovedTelemetryTwoChange(r, change)
	if err != nil {
		return err
	}

	tenantId := xhttp.GetTenantId(r)
	if err := DeleteTelemetryTwoChange(r, tenantId, change.ID); err != nil {
		return err
	}
	userName := auth.GetUserNameOrUnknown(r)
	log.Infof("Change approved by %s: %v", userName, approvedChange)
	return nil
}

func cancelApprovedTelemetryTwoChangesByEntityId(r *http.Request, entityIdsToByCancelChanges []string, changeIdsToBeExcluded []string) error {
	tenantId := xhttp.GetTenantId(r)
	writeApplication, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
	if err != nil {
		return err
	}
	for _, entityId := range entityIdsToByCancelChanges {
		changes := GetTelemetryTwoChangesByEntityId(tenantId, entityId)
		for _, change := range changes {
			if !xshared.ApplicationTypeEquals(writeApplication, change.ApplicationType) {
				continue
			}
			if !xwutil.Contains(changeIdsToBeExcluded, change.ID) {
				if err := DeleteTelemetryTwoChange(r, tenantId, change.ID); err != nil {
					return err
				}
				userName := auth.GetUserNameOrUnknown(r)
				log.Infof("Automatically canceled change by %s: %v", userName, change)
			}
		}
	}
	return nil
}
