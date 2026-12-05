package gateway

import (
	"errors"
	"net/http"

	"launcher/pkg/profile"
)

const VolumePath = "/__mp/profile/volume"

type volumeRequest struct {
	Volume      *float64 `json:"volume"`
	LastVolume  *float64 `json:"lastVolume"`
	OnlyIfEmpty bool     `json:"onlyIfEmpty"`
}

type volumeResponse struct {
	*profile.VolumePreference
	HasVolume bool `json:"hasVolume"`
}

func (g *Gateway) handleVolume(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		value := g.volume.Get()
		writeJSON(w, http.StatusOK, volumeResponse{VolumePreference: value, HasVolume: value != nil})
	case http.MethodPut:
		if g.volume == nil {
			writeJSONError(w, http.StatusServiceUnavailable, "本机音量记忆暂不可用")
			return
		}
		var body volumeRequest
		if !g.accountJSON(w, r, &body) {
			return
		}
		value, err := g.volume.Set(body.Volume, body.LastVolume, body.OnlyIfEmpty)
		switch {
		case errors.Is(err, profile.ErrVolume):
			writeJSONError(w, http.StatusBadRequest, err.Error())
		case err != nil:
			writeJSONError(w, http.StatusServiceUnavailable, "本机音量记忆暂时无法保存")
		default:
			writeJSON(w, http.StatusOK, volumeResponse{VolumePreference: &value, HasVolume: true})
		}
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}
