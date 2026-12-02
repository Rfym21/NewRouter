package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"new-router/common"
	"new-router/constant"
	"new-router/model"
	"new-router/setting"
	"new-router/setting/ratio_setting"
)

func TestModelSquarePreservesUserSpecificGroupsAndRatios(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	originalUsable := setting.UserUsableGroups2JSONString()
	originalRatios := ratio_setting.GroupRatio2JSONString()
	originalUserRatios := ratio_setting.UserGroupRatio2JSONString()
	userGroups := ratio_setting.GetGroupRatioSetting().UserSpecialUsableGroup
	originalUserGroups := userGroups.ReadAll()
	originalExport := common.DataExportEnabled
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsable))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalRatios))
		require.NoError(t, ratio_setting.UpdateUserGroupRatioByJSONString(originalUserRatios))
		userGroups.Clear()
		userGroups.AddAll(originalUserGroups)
		common.DataExportEnabled = originalExport
		model.InvalidatePricingCache()
	})
	common.DataExportEnabled = false
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Public","public":"Public"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"public":3,"internal":2}`))
	require.NoError(t, ratio_setting.UpdateUserGroupRatioByJSONString(`{"10101":{"internal":{"mode":"override","value":0.4}}}`))
	userGroups.Set("10101", map[string]string{"+:internal": "Personal", "-:public": ""})
	require.NoError(t, db.Create(&[]model.Ability{
		{Model: "custom-private", Group: "internal", ChannelId: 1, Enabled: true},
		{Model: "custom-public", Group: "public", ChannelId: 1, Enabled: true},
		{Model: "custom-shared", Group: "default", ChannelId: 1, Enabled: true},
		{Model: "custom-shared", Group: "internal", ChannelId: 1, Enabled: true},
	}).Error)
	model.InvalidatePricingCache()

	type response struct {
		Success     bool               `json:"success"`
		Data        []model.Pricing    `json:"data"`
		GroupRatio  map[string]float64 `json:"group_ratio"`
		UsableGroup map[string]string  `json:"usable_group"`
	}
	requestPricing := func(userID int) response {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
		if userID > 0 {
			ctx.Set("id", userID)
			common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
		}
		GetPricing(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
		var result response
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &result))
		require.True(t, result.Success)
		return result
	}

	member := requestPricing(10101)
	memberModels := pricingByModelName(member.Data)
	assert.Contains(t, memberModels, "custom-private")
	assert.NotContains(t, memberModels, "custom-public")
	assert.ElementsMatch(t, []string{"default", "internal"}, memberModels["custom-shared"].EnableGroup)
	assert.Equal(t, 0.4, member.GroupRatio["internal"])
	assert.NotContains(t, member.GroupRatio, "public")
	assert.Contains(t, member.UsableGroup, "internal")

	guest := requestPricing(0)
	guestModels := pricingByModelName(guest.Data)
	assert.NotContains(t, guestModels, "custom-private")
	assert.Contains(t, guestModels, "custom-public")
	assert.Equal(t, []string{"default"}, guestModels["custom-shared"].EnableGroup)
	assert.NotContains(t, guest.GroupRatio, "internal")
	assert.NotContains(t, guest.UsableGroup, "internal")
	assert.Contains(t, pricingByModelName(requestPricing(10101).Data), "custom-private")
}
