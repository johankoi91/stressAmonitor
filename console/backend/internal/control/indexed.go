package control

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"rtcstress/internal/scenario"
)

func (h *HTTP) indexedRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/scenario/indexed-draft", func(w http.ResponseWriter, r *http.Request) {
		var config scenario.Config
		if !decode(w, r, &config) {
			return
		}
		draft, err := scenario.IndexedDraft(config)
		if err != nil {
			reply(w, 400, map[string]string{"error": err.Error()})
			return
		}
		reply(w, 200, draft)
	})
	mux.HandleFunc("POST /api/scenario/preview", func(w http.ResponseWriter, r *http.Request) {
		var config scenario.Config
		if !decode(w, r, &config) {
			return
		}
		if !config.Indexed() {
			reply(w, 400, map[string]string{"error": "请使用频道索引分配模式"})
			return
		}
		pool, err := scenario.PreviewIndexed(config)
		if err != nil {
			reply(w, 400, map[string]string{"error": err.Error()})
			return
		}
		response := map[string]any{"pool": pool, "plan": nil, "error": ""}
		if len(pool.Issues) > 0 {
			response["error"] = pool.Issues[0]
		} else {
			config, err = h.Manager.audio.Normalize(config)
			if err == nil {
				var plan scenario.Plan
				plan, err = scenario.Build(config)
				if err == nil {
					response["plan"] = plan
				}
			}
			if err != nil {
				response["error"] = err.Error()
			}
		}
		reply(w, 200, response)
	})
	mux.HandleFunc("GET /api/scenario/manifest", func(w http.ResponseWriter, r *http.Request) {
		settings, _ := h.Manager.Settings()
		plan, err := scenario.Build(settings.Config)
		if err != nil {
			reply(w, 400, map[string]string{"error": err.Error()})
			return
		}
		reply(w, 200, memberManifest(settings.Config, plan, settings.Hosts))
	})
}
func memberManifest(config scenario.Config, plan scenario.Plan, hosts []scenario.Host) map[string]any {
	names := map[string]string{}
	for _, host := range hosts {
		names[host.ID] = host.Name
	}
	type participant struct {
		NodeID       string `json:"nodeId"`
		NodeName     string `json:"nodeName,omitempty"`
		ChannelIndex int    `json:"channelIndex"`
		RoomNumber   string `json:"roomNumber"`
		UID          uint64 `json:"uid"`
		StreamUUID   string `json:"streamUuid"`
		UserUUID     string `json:"userUuid"`
		AudioState   int    `json:"audioState"`
		AudioSource  int    `json:"audioSource"`
	}
	participants := []participant{}
	for _, host := range plan.Hosts {
		for _, process := range host.Processes {
			for _, connection := range process.Connections {
				index, _ := config.ChannelIndex(connection.Channel)
				uid := strconv.FormatUint(connection.UID, 10)
				audio := 0
				if connection.AudioSource >= 0 {
					audio = 1
				}
				participants = append(participants, participant{host.TargetNode(), names[host.TargetNode()], index, connection.Channel, connection.UID, uid, uid, audio, connection.AudioSource})
			}
		}
	}
	data, _ := json.Marshal(struct {
		Plan      scenario.Plan
		Materials []string
	}{plan, config.MaterialFiles()})
	digest := sha256.Sum256(data)
	return map[string]any{"schemaVersion": 1, "scenarioVersion": hex.EncodeToString(digest[:]), "channelCount": config.Channels, "participantCount": len(participants), "participants": participants, "audioMaterials": config.MaterialFiles(), "audioMaterialLabels": config.MaterialLabels}
}
