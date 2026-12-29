package controller

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"new-router/common"
	"new-router/model"
	"new-router/pkg/jsplugin"
	"new-router/relay/helper"
	"new-router/relay/requestplugin"
	"new-router/relaykit/match"
	"new-router/setting/request_plugin_setting"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// maxRequestPluginOptionBytes bounds the stored instance list. It fits a
// full keyword list, and stays under MySQL's default max_allowed_packet of
// 4 MiB.
const maxRequestPluginOptionBytes = 3 << 20

// Bounds of an instance's models.
const (
	maxRequestPluginModels     = 100
	maxRequestPluginModelRunes = 128
)

// maxRequestPluginDryRunReplyBytes bounds the sample answer of a dry run.
const maxRequestPluginDryRunReplyBytes = 16 << 10

type requestPluginInstancesRequest struct {
	Instances []request_plugin_setting.Instance `json:"instances"`
}

func GetRequestPluginRedactionStats(ctx *gin.Context) {
	common.ApiSuccess(ctx, requestplugin.GetRedactionStats())
}

func GetRequestPluginInstances(c *gin.Context) {
	instances := request_plugin_setting.GetInstances()
	if instances == nil {
		instances = []request_plugin_setting.Instance{}
	}
	// Binding an instance to a channel needs no config, and a config may
	// hold the key of a service the root user set up.
	if c.GetInt("role") < common.RoleRootUser {
		bindable := make([]request_plugin_setting.Instance, len(instances))
		for i, instance := range instances {
			instance.Config = nil
			bindable[i] = instance
		}
		instances = bindable
	}
	common.ApiSuccess(c, gin.H{"instances": instances})
}

// GetRequestPluginSharedConfigs returns the plugin-level configs every
// instance of a plugin reads as ctx.shared. Only a root user may read them:
// a shared config may hold the key of a service the root user set up.
func GetRequestPluginSharedConfigs(c *gin.Context) {
	common.ApiSuccess(c, gin.H{"shared_configs": request_plugin_setting.GetSharedConfigs()})
}

type requestPluginSharedConfigsRequest struct {
	SharedConfigs map[string]json.RawMessage `json:"shared_configs"`
}

// UpdateRequestPluginSharedConfigs replaces the shared config of each plugin
// given, after checking it against the plugin's meta.sharedConfigSchema. A
// plugin left out keeps its saved shared config.
func UpdateRequestPluginSharedConfigs(c *gin.Context) {
	var request requestPluginSharedConfigsRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	normalized := make(map[string]json.RawMessage, len(request.SharedConfigs))
	for key, raw := range request.SharedConfigs {
		key = strings.TrimSpace(key)
		if key == "" {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("A shared config needs a plugin key"))
			return
		}
		plugin, ok := jsplugin.DefaultRegistry.GetIgnoringMasterSwitch(key)
		if !ok || !plugin.Meta.HasTransformPart() {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Plugin {{plugin}} is not installed or has no request processing hooks", map[string]any{"plugin": key}))
			return
		}
		config, err := plugin.ValidateSharedConfig(raw)
		if err != nil {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Plugin {{plugin}} has an invalid shared config: {{error}}", map[string]any{"plugin": key, "error": err.Error()}))
			return
		}
		normalized[key] = config
	}
	// A save replaces the plugins it names and leaves the others as saved.
	merged := request_plugin_setting.GetSharedConfigs()
	if merged == nil {
		merged = make(map[string]json.RawMessage, len(normalized))
	}
	for key, config := range normalized {
		merged[key] = config
	}
	encoded, err := common.Marshal(merged)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(encoded) > maxRequestPluginOptionBytes {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Request plugin settings must not exceed {{max}} bytes", map[string]any{"max": maxRequestPluginOptionBytes}))
		return
	}
	if err = model.UpdateOption(request_plugin_setting.SharedConfigsOption, string(encoded)); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"shared_configs": normalized})
}

// UpdateRequestPluginInstances replaces the instance list whole, in the order
// given. Each config is saved as the plugin validated it, with its defaults.
func UpdateRequestPluginInstances(c *gin.Context) {
	var request requestPluginInstancesRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	// A whole-list save must not drop or reshape the instances a host policy
	// owns: restore their saved form and append those the client left out.
	request.Instances = preserveManagedRequestPluginInstances(request.Instances)
	instances, err := normalizeRequestPluginInstances(request.Instances)
	if err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	encoded, err := common.Marshal(instances)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(encoded) > maxRequestPluginOptionBytes {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Request plugin settings must not exceed {{max}} bytes", map[string]any{"max": maxRequestPluginOptionBytes}))
		return
	}
	if err = model.UpdateOption(request_plugin_setting.InstancesOption, string(encoded)); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"instances": instances})
}

// preserveManagedRequestPluginInstances keeps the instances a host policy
// owns in the list they are saved with: a client may reorder or omit them,
// but not change their scope or ownership.
func preserveManagedRequestPluginInstances(instances []request_plugin_setting.Instance) []request_plugin_setting.Instance {
	managed := make(map[string]request_plugin_setting.Instance)
	for _, instance := range request_plugin_setting.GetInstances() {
		if instance.ManagedBy != "" {
			managed[instance.ID] = instance
		}
	}
	if len(managed) == 0 {
		return instances
	}
	kept := make(map[string]bool, len(managed))
	for index := range instances {
		if current, ok := managed[instances[index].ID]; ok {
			instances[index] = current
			kept[current.ID] = true
		}
	}
	for _, instance := range request_plugin_setting.GetInstances() {
		if instance.ManagedBy != "" && !kept[instance.ID] {
			instances = append(instances, instance)
		}
	}
	return instances
}

// normalizeRequestPluginInstances checks an instance list and returns it as
// it is saved: ids filled in, names trimmed and configs validated. An enabled
// instance needs an available plugin; a disabled one may keep a plugin that
// was removed or switched off, so the rest of the list can still be saved.
func normalizeRequestPluginInstances(instances []request_plugin_setting.Instance) ([]request_plugin_setting.Instance, error) {
	normalized := make([]request_plugin_setting.Instance, 0, len(instances))
	ids := make(map[string]bool, len(instances))
	savedInstances := map[string]request_plugin_setting.Instance{}
	for _, saved := range request_plugin_setting.GetInstances() {
		savedInstances[saved.ID] = saved
	}
	for _, instance := range instances {
		if instance.ID != "" {
			if ids[instance.ID] {
				return nil, common.NewMessage("Request plugin instance id {{id}} is used more than once", map[string]any{"id": instance.ID})
			}
			ids[instance.ID] = true
		}
	}
	for _, instance := range instances {
		if instance.ManagedBy == request_plugin_setting.RetiredPolicyOwner {
			continue
		}
		// Host policies own the entire instance, including media access and
		// scope approvals. A save or dry run can only reuse the stored copy.
		if instance.ManagedBy != "" {
			saved, ok := savedInstances[instance.ID]
			if !ok || saved.ManagedBy != instance.ManagedBy {
				return nil, common.NewMessage("Invalid parameters")
			}
			normalized = append(normalized, saved)
			continue
		}
		instance.Name = strings.TrimSpace(instance.Name)
		if instance.Name == "" || utf8.RuneCountInString(instance.Name) > 64 {
			return nil, common.NewMessage("Request plugin instance names must be 1 to 64 characters")
		}
		if instance.ID == "" {
			for instance.ID == "" || ids[instance.ID] {
				instance.ID = "rp_" + strings.ToLower(rand.Text()[:8])
			}
			ids[instance.ID] = true
		}
		if instance.Groups == nil {
			instance.Groups = []string{}
		}
		for _, group := range instance.Groups {
			if strings.TrimSpace(group) == "" {
				return nil, common.NewMessage("Request plugin instance {{name}} has an empty group", map[string]any{"name": instance.Name})
			}
		}
		models := make([]string, 0, len(instance.Models))
		for _, name := range instance.Models {
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, common.NewMessage("Request plugin instance {{name}} has an empty model name", map[string]any{"name": instance.Name})
			}
			if utf8.RuneCountInString(name) > maxRequestPluginModelRunes {
				return nil, common.NewMessage("Request plugin instance {{name}} has a model name longer than {{max}} characters", map[string]any{"name": instance.Name, "max": maxRequestPluginModelRunes})
			}
			if instance.PluginScope == nil && match.ValidateModelRule(name) != nil {
				return nil, common.NewMessage("Request plugin instance {{name}} has an invalid model regex {{rule}}", map[string]any{"name": instance.Name, "rule": name})
			}
			if !slices.Contains(models, name) {
				models = append(models, name)
			}
		}
		if len(models) > maxRequestPluginModels {
			return nil, common.NewMessage("Request plugin instance {{name}} lists more than {{max}} models", map[string]any{"name": instance.Name, "max": maxRequestPluginModels})
		}
		instance.Models = models
		if len(instance.Config) == 0 || string(instance.Config) == "null" {
			instance.Config = json.RawMessage("{}")
		}
		// Request processing does not follow the plugin master switch.
		plugin, ok := jsplugin.DefaultRegistry.GetIgnoringMasterSwitch(instance.Plugin)
		if ok && !plugin.Meta.HasTransformPart() {
			return nil, common.NewMessage("Plugin {{plugin}} has no request processing hooks", map[string]any{"plugin": instance.Plugin})
		}
		saved := savedInstances[instance.ID]
		if instance.MediaReadHash != "" && (!ok || instance.MediaReadHash != plugin.MediaReadHash()) {
			// Saving another instance must not silently approve a new source
			// or prevent keeping an inactive approval for the previous one.
			if saved.Plugin != instance.Plugin || saved.MediaReadHash != instance.MediaReadHash {
				return nil, common.NewMessage("Review media access for {{plugin}} again before saving", map[string]any{"plugin": instance.Plugin})
			}
		}
		if instance.PluginScope != nil {
			// The confirmed scope is the plugin's current one, sent back as
			// the administrator saw it. A saved instance may keep the scope
			// it confirmed before, so other edits of the list still save.
			var declared *jsplugin.TransformScope
			if ok {
				declared = plugin.Meta.Scope
			}
			confirmsDeclared := declared != nil && instance.PluginScope.Equal(declared.Models, declared.ChannelTypes)
			keepsSaved := saved.Plugin == instance.Plugin && saved.PluginScope != nil && saved.PluginScope.Equal(instance.PluginScope.Models, instance.PluginScope.ChannelTypes)
			if !confirmsDeclared && !keepsSaved {
				return nil, common.NewMessage("Plugin {{plugin}} changed where it runs; review it again before saving", map[string]any{"plugin": instance.Plugin})
			}
			instance.Global, instance.Groups, instance.Models = false, []string{}, []string{}
			instance.PluginScope = instance.PluginScope.Clone()
		}
		if !ok {
			if instance.Enabled {
				return nil, common.NewMessage("Plugin {{plugin}} is not installed or is turned off", map[string]any{"plugin": instance.Plugin})
			}
			normalized = append(normalized, instance)
			continue
		}
		config, err := plugin.ValidateConfig(instance.Config)
		if err != nil {
			return nil, common.NewMessage("Request plugin instance {{name}} has an invalid config: {{error}}", map[string]any{"name": instance.Name, "error": err.Error()})
		}
		instance.Config = config
		normalized = append(normalized, instance)
	}
	return normalized, nil
}

type requestPluginDryRunRequest struct {
	Format    string          `json:"format"`
	Path      string          `json:"path"`
	Model     string          `json:"model"`
	Group     string          `json:"group"`
	ChannelID int             `json:"channel_id"`
	Body      json.RawMessage `json:"body"`
	// Reply is an answer text to run the reply checks on.
	Reply *string `json:"reply"`
	// Client is the incoming client fingerprint the hooks read; nil runs as a
	// client the host did not recognize.
	Client *jsplugin.TransformClient `json:"client"`
	// Stream reports whether the request asks for a streaming answer.
	Stream bool `json:"stream"`
	// Instance is an unsaved instance to run alone instead of the saved ones.
	Instance *request_plugin_setting.Instance `json:"instance"`
}

// DryRunRequestPlugins runs the saved instances on a request body as a relay
// request would, with a channel's bindings, without sending or charging it.
// Given an unsaved instance, it runs that one alone, as the editor tries it.
func DryRunRequestPlugins(c *gin.Context) {
	var request requestPluginDryRunRequest
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	var body map[string]any
	if request.Format == "" || request.Model == "" || common.Unmarshal(request.Body, &body) != nil || body == nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("A dry run needs a format, a model and a JSON object body"))
		return
	}
	if request.Reply != nil && len(*request.Reply) > maxRequestPluginDryRunReplyBytes {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("A dry run reply must not exceed {{max}} bytes", map[string]any{"max": maxRequestPluginDryRunReplyBytes}))
		return
	}
	input := requestplugin.DryRunInput{
		Format:         request.Format,
		Path:           request.Path,
		Model:          request.Model,
		Group:          request.Group,
		Body:           request.Body,
		ModifierEffort: helper.ModelModifierEffort(request.Model),
		User:           jsplugin.TransformUser{ID: c.GetInt("id"), Username: c.GetString("username")},
		Client:         request.Client,
		Stream:         request.Stream,
		Reply:          request.Reply,
	}
	if request.Instance != nil {
		instance := *request.Instance
		instance.Enabled = true
		if strings.TrimSpace(instance.Name) == "" {
			instance.Name = instance.Plugin
		}
		normalized, err := normalizeRequestPluginInstances([]request_plugin_setting.Instance{instance})
		if err != nil {
			common.ApiErrorStatus(c, http.StatusBadRequest, err)
			return
		}
		if len(normalized) != 1 {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
			return
		}
		input.Instance = &normalized[0]
	}
	if request.ChannelID > 0 {
		channel, err := model.GetChannelById(request.ChannelID, false)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Channel does not exist"))
			return
		}
		if err != nil {
			common.ApiError(c, err)
			return
		}
		input.Channel = &jsplugin.TransformChannel{ID: channel.Id, Type: channel.Type}
		input.Bound = channel.GetSetting().RequestPlugins
	}
	common.ApiSuccess(c, requestplugin.DryRun(c.Request.Context(), input))
}
