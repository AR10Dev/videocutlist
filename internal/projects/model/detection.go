package model

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
)

type DetectionKind string

const (
	DetectSilence DetectionKind = "silence"
	DetectBlack   DetectionKind = "black"
	DetectScene   DetectionKind = "scene"
)

func (k DetectionKind) Valid() bool {
	return k == DetectSilence || k == DetectBlack || k == DetectScene
}

type Candidate struct {
	ID              string        `json:"id"`
	MediaID         string        `json:"mediaId"`
	ProjectID       string        `json:"projectId"`
	ProjectRevision int64         `json:"projectRevision"`
	StartMS         int64         `json:"startMs"`
	EndMS           int64         `json:"endMs"`
	PointMS         *int64        `json:"pointMs,omitzero"`
	Source          DetectionKind `json:"source"`
}

type candidateJSON struct {
	ID              string        `json:"id"`
	MediaID         string        `json:"mediaId"`
	ProjectID       string        `json:"projectId"`
	ProjectRevision int64         `json:"projectRevision"`
	StartMS         *int64        `json:"startMs,omitzero"`
	EndMS           *int64        `json:"endMs,omitzero"`
	PointMS         *int64        `json:"pointMs,omitzero"`
	Source          DetectionKind `json:"source"`
}

func (c Candidate) MarshalJSON() ([]byte, error) {
	payload := candidateJSON{ID: c.ID, MediaID: c.MediaID, ProjectID: c.ProjectID, ProjectRevision: c.ProjectRevision, Source: c.Source}
	if c.Source == DetectScene {
		point := c.PointMS
		if point == nil && c.EndMS > c.StartMS && c.EndMS-c.StartMS == 1 {
			point = new(c.StartMS)
		}
		payload.PointMS = point
	} else {
		start, end := c.StartMS, c.EndMS
		payload.StartMS, payload.EndMS = &start, &end
	}
	return json.Marshal(payload)
}

func (c *Candidate) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var payload struct {
		candidateJSON
		Confidence jsontext.Value `json:"confidence"`
	}
	if err := json.UnmarshalDecode(decoder, &payload); err != nil {
		return err
	}
	*c = Candidate{ID: payload.ID, MediaID: payload.MediaID, ProjectID: payload.ProjectID, ProjectRevision: payload.ProjectRevision, Source: payload.Source}
	if payload.StartMS != nil {
		c.StartMS = *payload.StartMS
	}
	if payload.EndMS != nil {
		c.EndMS = *payload.EndMS
	}
	c.PointMS = payload.PointMS
	if c.Source == DetectScene && c.PointMS == nil && payload.StartMS != nil && payload.EndMS != nil && *payload.EndMS > *payload.StartMS && *payload.EndMS-*payload.StartMS == 1 {
		point := *payload.StartMS
		c.PointMS = &point
	}
	return nil
}

func ValidateCandidate(c Candidate, durationMS int64, mediaID, projectID string, revision int64) error {
	if c.ID == "" || c.MediaID != mediaID || c.ProjectID != projectID || c.ProjectRevision != revision || !c.Source.Valid() {
		return errors.New("stale or invalid candidate")
	}
	if c.Source == DetectScene {
		if c.PointMS == nil || *c.PointMS < 0 || *c.PointMS > durationMS {
			return errors.New("invalid candidate point")
		}
		return nil
	}
	if c.PointMS != nil || durationMS < 0 || c.StartMS < 0 || c.StartMS >= c.EndMS || c.EndMS > durationMS {
		return errors.New("invalid candidate range")
	}
	return nil
}
