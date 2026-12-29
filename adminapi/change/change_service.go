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
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	xcommon "github.com/rdkcentral/xconfadmin/common"

	"github.com/rdkcentral/xconfadmin/adminapi/auth"
	xhttp "github.com/rdkcentral/xconfadmin/http"
	xshared "github.com/rdkcentral/xconfadmin/shared"
	xchange "github.com/rdkcentral/xconfadmin/shared/change"
	xutil "github.com/rdkcentral/xconfadmin/util"
	xwcommon "github.com/rdkcentral/xconfwebconfig/common"
	"github.com/rdkcentral/xconfwebconfig/shared"
	xwshared "github.com/rdkcentral/xconfwebconfig/shared"
	xwchange "github.com/rdkcentral/xconfwebconfig/shared/change"
	"github.com/rdkcentral/xconfwebconfig/shared/logupload"

	"github.com/google/uuid"
	log "github.com/sirupsen/logrus"
)

func GetApprovedAll(tenantId string, applicationType string) ([]*xwchange.ApprovedChange, error) {
	approvedChangesAll := xchange.GetApprovedChangeList(tenantId)
	approvedChanges := []*xwchange.ApprovedChange{}
	for _, approvedChange := range approvedChangesAll {
		if xshared.ApplicationTypeEquals(applicationType, approvedChange.ApplicationType) || xshared.ApplicationTypeEquals(applicationType, xwshared.ALL) {
			approvedChanges = append(approvedChanges, approvedChange)
		}
	}
	sort.Slice(approvedChanges, func(i, j int) bool {
		return approvedChanges[i].Updated < approvedChanges[j].Updated
	})
	return approvedChanges, nil
}

func Delete(tenantId string, changeId string) (*xwchange.Change, error) {
	err := beforeDelete(tenantId, changeId)
	if err != nil {
		return nil, err
	}
	change := xchange.GetOneChange(tenantId, changeId)
	xchange.DeleteOneChange(tenantId, changeId)
	return change, nil
}

func beforeSavingChange(r *http.Request, change *xwchange.Change) error {
	if change != nil && change.ApplicationType == "" {
		application, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
		if err != nil {
			return err
		}
		change.ApplicationType = application
	}
	if change.ID == "" {
		change.ID = uuid.New().String()
	}
	err := validateChange(*change)
	if err != nil {
		return err
	}

	tenantId := xhttp.GetTenantId(r)
	return validateAllChanges(tenantId, change)
}

func beforeSavingApprovedChange(r *http.Request, change *xwchange.Change) error {
	if change != nil && change.ApplicationType == "" {
		application, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
		if err != nil {
			return err
		}
		change.ApplicationType = application
	}

	return validateApprovedChange(*change)
}

func validateChange(pendingChange xwchange.PendingChange) error {
	if pendingChange == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Change is empty")
	}
	if pendingChange.GetID() == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Id is blank")
	}
	if pendingChange.GetAuthor() == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Author is empty")
	}
	if pendingChange.GetEntityID() == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Entity id is empty")
	}
	if pendingChange.GetOperation() == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Operation is empty")
	}
	if (xwchange.Create == pendingChange.GetOperation() || xwchange.Update == pendingChange.GetOperation()) && pendingChange.GetNewEntity().IsEmpty() {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "New entity is empty")
	}
	if (xwchange.Delete == pendingChange.GetOperation() || xwchange.Update == pendingChange.GetOperation()) && pendingChange.GetOldEntity().IsEmpty() {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Old entity is empty")
	}

	return nil
}

func validateApprovedChange(change xwchange.PendingChange) error {
	validateChange(change)
	if change.GetApprovedUser() == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Approved user is empty")
	}
	return nil
}

func validateAllChanges(tenantId string, change *xwchange.Change) error {
	changes := GetChangesByEntityId(tenantId, change.EntityID)
	for _, existingChange := range changes {
		if existingChange.EqualChangeData(change) {
			return xwcommon.NewRemoteErrorAS(http.StatusConflict, "The same change already exists")
		}
	}
	return nil
}

func beforeDelete(tenantId string, id string) error {
	if id == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Id is blank")
	}
	change := xchange.GetOneChange(tenantId, id)
	if change == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, " Change with "+id+" id does not exist")
	}
	return nil
}

func validateChangeApplicationType(r *http.Request, applicationType string) error {
	writeApplication, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
	if err != nil {
		return err
	}
	if !xshared.ApplicationTypeEquals(writeApplication, applicationType) {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest,
			fmt.Sprintf("Current ApplicationType %s doesn't match with entity's ApplicationType: %s", writeApplication, applicationType))
	}
	return nil
}

func CreateApprovedChange(r *http.Request, change *xwchange.Change) (*xwchange.ApprovedChange, error) {
	err := beforeSavingApprovedChange(r, change)
	if err != nil {
		return nil, err
	}

	tenantId := xhttp.GetTenantId(r)
	approvedChange := xwchange.ApprovedChange(*change)
	xchange.SetOneApprovedChange(tenantId, &approvedChange)
	jsonBytes, _ := json.Marshal(change)
	log.Info("ApprovedChange saved: {}", string(jsonBytes))
	return &approvedChange, nil
}

func Revert(r *http.Request, approvedId string) error {
	if approvedId == "" {
		return xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Id is blank")
	}
	tenantId := xhttp.GetTenantId(r)
	approvedChange := xchange.GetOneApprovedChange(tenantId, approvedId)
	if approvedChange == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, "ApprovedChange with "+approvedId+" id does not exist")
	}
	if err := validateChangeApplicationType(r, approvedChange.ApplicationType); err != nil {
		return err
	}
	if xwchange.Delete == approvedChange.Operation {
		if err := revertDelete(r, approvedId, approvedChange); err != nil {
			return err
		}
	} else {
		if err := revertCreateOrUpdateChange(r, approvedId, approvedChange.EntityID, approvedChange); err != nil {
			return err
		}
	}
	userName := auth.GetUserNameOrUnknown(r)
	log.Info("Change has been reverted by {}: {}", userName, approvedChange)
	return nil
}

func revertDelete(r *http.Request, id string, approvedChange *xwchange.ApprovedChange) error {
	if _, err := CreatePermanentTelemetryProfile(r, approvedChange.OldEntity); err != nil {
		return err
	}
	tenantId := xhttp.GetTenantId(r)
	return xchange.DeleteOneApprovedChange(tenantId, id)
}

func revertCreateOrUpdateChange(r *http.Request, changeId string, entityId string, approvedChange *xwchange.ApprovedChange) error {
	tenantId := xhttp.GetTenantId(r)
	entityToRevert := logupload.GetOnePermanentTelemetryProfile(tenantId, entityId)
	if entityToRevert == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, "Entity with id: "+entityId+" does not exist")
	}
	// in Java, equalPendingEntities(PermanentTelemetryProfile oldEntity, PermanentTelemetryProfile newEntity) always returns true
	//if (equalPendingEntities(approvedChange.getNewEntity(), entityToRevert)) { is being ignored
	if xwchange.Create == approvedChange.Operation {
		if _, err := DeletePermanentTelemetryProfile(r, entityToRevert.ID); err != nil {
			return err
		}
	} else {
		if _, err := UpdatePermanentTelemetryProfile(r, tenantId, approvedChange.OldEntity); err != nil {
			return err
		}
	}
	return xchange.DeleteOneApprovedChange(tenantId, changeId)
}

func CancelChange(r *http.Request, changeId string) error {
	tenantId := xhttp.GetTenantId(r)
	change := xchange.GetOneChange(tenantId, changeId)
	if change == nil {
		return xwcommon.NewRemoteErrorAS(http.StatusNotFound, "Change with "+changeId+" id does not exist")
	}
	if err := validateChangeApplicationType(r, change.ApplicationType); err != nil {
		return err
	}
	canceledChange, err := Delete(tenantId, changeId)
	if err != nil {
		return err
	}
	userName := auth.GetUserNameOrUnknown(r)
	log.Info("Change has been canceled by {}: {}", userName, canceledChange)
	return nil
}

func GroupChanges(changes []*xwchange.Change) map[string][]*xwchange.Change {
	groupedChanges := make(map[string][]*xwchange.Change)
	for _, change := range changes {
		groupChange(change, groupedChanges)
	}
	return groupedChanges
}

func groupChange(change *xwchange.Change, groupedChanges map[string][]*xwchange.Change) {
	if _, ok := groupedChanges[change.EntityID]; ok && groupedChanges[change.EntityID] != nil {
		groupedChanges[change.EntityID] = append(groupedChanges[change.EntityID], change)
	} else {
		var changeList []*xwchange.Change
		groupedChanges[change.EntityID] = append(changeList, change)
	}
}

func GroupApprovedChanges(changes []*xwchange.ApprovedChange) map[string][]*xwchange.ApprovedChange {
	groupedChanges := make(map[string][]*xwchange.ApprovedChange)
	for _, change := range changes {
		groupApprovedChange(change, groupedChanges)
	}
	return groupedChanges
}

func groupApprovedChange(change *xwchange.ApprovedChange, groupedChanges map[string][]*xwchange.ApprovedChange) {
	if _, ok := groupedChanges[change.EntityID]; ok && groupedChanges[change.EntityID] != nil {
		groupedChanges[change.EntityID] = append(groupedChanges[change.EntityID], change)
	} else {
		var changeList []*xwchange.ApprovedChange
		groupedChanges[change.EntityID] = append(changeList, change)
	}
}

func GetChangedEntityIds(tenantId string, applicationType string) *[]string {
	ids := []string{}
	changeList := xchange.GetChangeList(tenantId)
	for _, change := range changeList {
		if xshared.ApplicationTypeEquals(applicationType, change.ApplicationType) {
			ids = append(ids, change.EntityID)
		}
	}
	return &ids
}

func GetChangesByEntityIds(tenantId string, changeIds *[]string) ([]*xwchange.Change, error) {
	changes := []*xwchange.Change{}
	for _, id := range *changeIds {
		if id == "" {
			return nil, xwcommon.NewRemoteErrorAS(http.StatusBadRequest, "Id is blank")
		}
		change := xchange.GetOneChange(tenantId, id)
		if change == nil {
			return nil, xwcommon.NewRemoteErrorAS(http.StatusNotFound, "Factory with "+id+" id does not exist")
		}
		changes = append(changes, change)
	}
	sort.Slice(changes, func(i, j int) bool {
		return changes[i].Updated < changes[j].Updated
	})
	return changes, nil
}

func GetChangesByEntityId(tenantId, entityId string) []*xwchange.Change {
	result := []*xwchange.Change{}
	changes := xchange.GetChangeList(tenantId)
	for _, change := range changes {
		if change.EntityID == entityId {
			result = append(result, change)
		}
	}
	return result
}

func Approve(r *http.Request, id string) (*xwchange.ApprovedChange, error) {
	tenantId := xhttp.GetTenantId(r)
	change := xchange.GetOneChange(tenantId, id)
	if change == nil {
		return nil, xwcommon.NewRemoteErrorAS(http.StatusNotFound, "Change with "+id+" id does not exist")
	}
	if err := validateChangeApplicationType(r, change.ApplicationType); err != nil {
		return nil, err
	}

	var err error
	var approvedChange *xwchange.ApprovedChange
	switch {
	case xwchange.Create == change.Operation:
		_, err = CreatePermanentTelemetryProfile(r, change.NewEntity)
	case xwchange.Update == change.Operation:
		_, err = UpdatePermanentTelemetryProfile(r, tenantId, change.NewEntity)
	case xwchange.Delete == change.Operation:
		_, err = DeletePermanentTelemetryProfile(r, change.OldEntity.ID)
	}
	if err != nil {
		return nil, err
	} else {
		approvedChange, err = SaveToApprovedAndCleanUpChange(r, change)
		if err != nil {
			return nil, err
		}
	}

	changesByProfileId := GetChangesByEntityId(tenantId, change.EntityID)
	err = CancelApprovedChangesByEntityId(r, getChangeIds(changesByProfileId), []string{})
	if err != nil {
		return nil, err
	}

	return approvedChange, nil
}

func getChangeIds(changes []*xwchange.Change) []string {
	changeIds := []string{}
	for _, change := range changes {
		changeIds = append(changeIds, change.EntityID)
	}
	return changeIds
}

func ApproveChanges(r *http.Request, changeIds *[]string) (map[string]string, error) {
	tenantId := xhttp.GetTenantId(r)
	changesToApprove, err := GetChangesByEntityIds(tenantId, changeIds)
	if err != nil {
		return nil, err
	}
	errorMessages := make(map[string]string)
	mergedUpdateChangesByEntityId := make(map[string]*logupload.PermanentTelemetryProfile)
	entityToByCancelChange := []string{}
	for _, change := range changesToApprove {
		if err := validateChangeApplicationType(r, change.ApplicationType); err != nil {
			logAndCollectChangeException(change, err, errorMessages)
			continue
		}
		var err error
		switch {
		case xwchange.Create == change.Operation:
			_, err = CreatePermanentTelemetryProfile(r, change.NewEntity)
		case xwchange.Update == change.Operation:
			mergeResult := ApplyUpdateChange(mergedUpdateChangesByEntityId[change.EntityID], change)
			mergedUpdateChangesByEntityId[mergeResult.ID] = mergeResult
			_, err = UpdatePermanentTelemetryProfile(r, tenantId, mergeResult)
		case xwchange.Delete == change.Operation:
			_, err = DeletePermanentTelemetryProfile(r, change.OldEntity.ID)
		}
		if err != nil {
			logAndCollectChangeException(change, err, errorMessages)
		} else {
			_, err = SaveToApprovedAndCleanUpChange(r, change)
			if err != nil {
				logAndCollectChangeException(change, err, errorMessages)
			} else {
				entityToByCancelChange = append(entityToByCancelChange, change.EntityID)
			}
		}
	}
	keys := make([]string, 0, len(errorMessages))
	for k := range errorMessages {
		keys = append(keys, k)
	}
	CancelApprovedChangesByEntityId(r, entityToByCancelChange, keys)
	return errorMessages, nil
}

func SaveToApprovedAndCleanUpChange(r *http.Request, change *xwchange.Change) (*xwchange.ApprovedChange, error) {
	tenantId := xhttp.GetTenantId(r)
	userName := auth.GetUserNameOrUnknown(r)
	change.ApprovedUser = userName
	approvedChange, err := CreateApprovedChange(r, change)
	if err != nil {
		return approvedChange, err
	}
	Delete(tenantId, change.ID)
	log.Info("Change approved by {}: {}", userName, approvedChange)
	return approvedChange, nil
}

func CancelApprovedChangesByEntityId(r *http.Request, entityIdsToByCancelChanges []string, changeIdsToBeExcluded []string) error {
	tenantId := xhttp.GetTenantId(r)
	writeApplication, err := auth.CanWrite(r, auth.CHANGE_ENTITY)
	if err != nil {
		return err
	}
	for _, entityId := range entityIdsToByCancelChanges {
		changes := GetChangesByEntityId(tenantId, entityId)
		for _, changeByEntityId := range changes {
			if !xshared.ApplicationTypeEquals(writeApplication, changeByEntityId.ApplicationType) {
				continue
			}
			if !xutil.StringSliceContains(changeIdsToBeExcluded, changeByEntityId.ID) {
				_, err := Delete(tenantId, changeByEntityId.ID)
				if err != nil {
					return err
				}
				userName := auth.GetUserNameOrUnknown(r)
				log.Info("Automatically canceled change by {}: {}", userName, changeByEntityId)
			}
		}
	}
	return nil
}

func logAndCollectChangeException(change *xwchange.Change, err error, errorMessages map[string]string) {
	errMsg := fmt.Sprintf("ApprovingException:  %v", err)
	log.Error(errMsg)
	errorMessages[change.ID] = errMsg
}

func RevertChanges(r *http.Request, changeIds *[]string) (map[string]string, error) {
	tenantId := xhttp.GetTenantId(r)
	changesToRevert := []*xwchange.ApprovedChange{}
	for _, changeId := range *changeIds {
		approvedChange := xchange.GetOneApprovedChange(tenantId, changeId)
		if approvedChange == nil {
			return nil, xwcommon.NewRemoteErrorAS(http.StatusNotFound, "ApprovedChange with "+changeId+" id does not exist")
		}
		changesToRevert = append(changesToRevert, approvedChange)
	}
	sort.Slice(changesToRevert, func(i, j int) bool {
		return changesToRevert[i].Updated < changesToRevert[j].Updated
	})
	errorMessages := make(map[string]string)
	for _, approvedChange := range changesToRevert {
		err := Revert(r, approvedChange.ID)
		if err != nil {
			log.Error("RevertingException: ", err.Error())
			errorMessages[approvedChange.ID] = err.Error()
		}
	}
	return errorMessages, nil
}

func FindByContextForChanges(tenantId string, searchContext map[string]string) []*xwchange.Change {
	changes := xchange.GetChangeList(tenantId)
	changesFound := []*xwchange.Change{}
	for _, change := range changes {
		if applicationType, ok := xutil.FindEntryInContext(searchContext, xwcommon.APPLICATION_TYPE, false); ok {
			if applicationType != "" && applicationType != shared.ALL {
				if !xshared.ApplicationTypeEquals(applicationType, change.ApplicationType) {
					continue
				}
			}
		}
		if author, ok := xutil.FindEntryInContext(searchContext, xcommon.AUTHOR, false); ok {
			if author != "" {
				if !strings.Contains(change.Author, author) {
					continue
				}
			}
		}
		if profileName, ok := xutil.FindEntryInContext(searchContext, xcommon.ENTITY, false); ok {
			if profileName != "" {
				entity := change.NewEntity
				if entity == nil {
					entity = change.OldEntity
					if entity == nil {
						continue
					}
				}
				if !strings.Contains(entity.Name, profileName) {
					continue
				}
			}
		}
		changesFound = append(changesFound, change)
	}
	return changesFound
}

func FindByContextForApprovedChanges(r *http.Request, searchContext map[string]string) []*xwchange.ApprovedChange {
	tenantId := xhttp.GetTenantId(r)
	approvedChanges := xchange.GetApprovedChangeList(tenantId)
	changesFound := []*xwchange.ApprovedChange{}
	for _, change := range approvedChanges {
		if applicationType, ok := xutil.FindEntryInContext(searchContext, xwcommon.APPLICATION_TYPE, false); ok {
			if applicationType != "" && applicationType != xwshared.ALL {
				if !xshared.ApplicationTypeEquals(applicationType, change.ApplicationType) {
					continue
				}
			}
		}
		if author, ok := xutil.FindEntryInContext(searchContext, xcommon.AUTHOR, false); ok {
			if author != "" {
				if !strings.Contains(change.Author, author) {
					continue
				}
			}
		}
		if profileName, ok := xutil.FindEntryInContext(searchContext, xcommon.PROFILE_NAME, false); ok {
			if profileName != "" {
				entity := change.NewEntity
				if entity == nil {
					entity = change.OldEntity
					if entity == nil {
						continue
					}
				}
				if !strings.Contains(entity.Name, profileName) {
					continue
				}
			}
		}
		changesFound = append(changesFound, change)
	}
	return changesFound
}
