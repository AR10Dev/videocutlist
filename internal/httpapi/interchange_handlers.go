package httpapi

import (
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"

	"videocutlist/internal/httpapi/transport"
	"videocutlist/internal/projects"
	"videocutlist/internal/projects/interchange"
	"videocutlist/internal/projects/model"
)

type interchangeTarget struct {
	projectID, itemID, format string
	revision                  int64
}

func optionalText[T ~string](value *T) string {
	if value == nil {
		return ""
	}
	return string(*value)
}

func (s *Server) automation(w http.ResponseWriter, r *http.Request, id string) {
	if r.Header.Get("Origin") != "" || !listenerLoopback(s.config.ListenerAddress) || !s.config.RequireAutomationAuth {
		httpx.Error(w, http.StatusForbidden, "automation_forbidden", "Automation is unavailable.", id)
		return
	}
	if r.ContentLength > maxAutomationBodyBytes {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large.", id)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxAutomationBodyBytes+1))
	if err != nil || len(body) > maxAutomationBodyBytes {
		httpx.Error(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body is too large.", id)
		return
	}
	var command transport.AutomationCommand
	if err := json.Unmarshal(body, &command, json.RejectUnknownMembers(true)); err != nil || command.Action == "" {
		httpx.Error(w, http.StatusBadRequest, "invalid_command", "Command is invalid.", id)
		return
	}

	switch command.Action {
	case "project.import", "project.export":
		target := interchangeTarget{
			projectID: optionalText(command.ProjectId),
			itemID:    optionalText(command.ProjectItemId),
			format:    optionalText(command.Format),
		}
		input := optionalText(command.Input)
		if !validProjectID(target.projectID) || !validInterchangeFormat(target.format) || (command.Action == "project.import" && input == "") {
			httpx.Error(w, http.StatusBadRequest, "invalid_command", "Command is invalid.", id)
			return
		}
		if command.Action == "project.import" {
			if command.ProjectRevision != nil {
				target.revision = int64(*command.ProjectRevision)
			}
			saved, ok := s.importCutList(w, r, id, target, strings.NewReader(input))
			if !ok {
				return
			}
			httpx.WriteJSON(w, http.StatusOK, transport.Automation200JSONResponseBody0{ProjectId: saved.ID})
		} else {
			data, ok := s.exportCutList(w, r, id, target)
			if !ok {
				return
			}
			httpx.WriteJSON(w, http.StatusOK, transport.Automation200JSONResponseBody1{Filename: "cutlist." + target.format, Content: string(data)})
		}
	case "job.status":
		jobID := optionalText(command.JobId)
		if !validJobID(jobID) {
			httpx.Error(w, http.StatusBadRequest, "invalid_command", "Command is invalid.", id)
			return
		}
		s.getJob(w, r, jobID, id)
	default:
		httpx.Error(w, http.StatusBadRequest, "unsupported_command", "Command is not supported.", id)
	}
}

func (s *Server) interchangeItem(w http.ResponseWriter, r *http.Request, id string, target interchangeTarget) (projects.Project, *model.ProjectItem) {
	project, err := s.config.Projects.Get(r.Context(), target.projectID)
	if err != nil {
		resourceError(w, id, err)
		return projects.Project{}, nil
	}
	for i := range project.Items {
		item := &project.Items[i]
		if item.ID == target.itemID || (target.itemID == "" && len(project.Items) == 1) {
			return project, item
		}
	}
	httpx.Error(w, http.StatusConflict, "project_item_required", "Select one project item.", id)
	return projects.Project{}, nil
}

func listenerLoopback(address string) bool {
	ip := net.ParseIP(address)
	return ip != nil && ip.IsLoopback()
}

func routeTarget(r *http.Request, projectID string) interchangeTarget {
	return interchangeTarget{projectID: projectID, itemID: r.URL.Query().Get("itemId"), format: r.PathValue("format")}
}

func (s *Server) importInterchange(w http.ResponseWriter, r *http.Request, projectID, id string) {
	target := routeTarget(r, projectID)
	target.revision, _ = strconv.ParseInt(r.URL.Query().Get("revision"), 10, 64)
	if saved, ok := s.importCutList(w, r, id, target, r.Body); ok {
		writeProjectJSON(w, http.StatusOK, id, saved)
	}
}

func (s *Server) importCutList(w http.ResponseWriter, r *http.Request, id string, target interchangeTarget, input io.Reader) (projects.Project, bool) {
	if target.revision < 1 {
		httpx.Error(w, http.StatusBadRequest, "invalid_revision", "Provide the project revision before importing.", id)
		return projects.Project{}, false
	}
	project, item := s.interchangeItem(w, r, id, target)
	if item == nil {
		return projects.Project{}, false
	}
	if target.revision != project.Revision {
		httpx.Error(w, http.StatusConflict, "revision_conflict", "Project changed. Reload before importing.", id)
		return projects.Project{}, false
	}
	media, err := s.config.Media.Get(r.Context(), item.MediaID)
	if err != nil {
		resourceError(w, id, err)
		return projects.Project{}, false
	}
	decode := interchange.ParseCSV
	if target.format == "chapters" {
		decode = interchange.ParseChapters
	}
	body, err := io.ReadAll(io.LimitReader(input, interchange.MaxInputBytes+1))
	var segments []model.Segment
	if err == nil {
		segments, err = decode(body, media.DurationMS)
	}
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid_interchange", "Interchange input is invalid.", id)
		return projects.Project{}, false
	}
	item.Segments = segments
	saved, err := s.config.Projects.Save(r.Context(), target.projectID, projects.ProjectInput{Revision: project.Revision, Document: project.Document})
	if err != nil {
		projectError(w, id, err)
		return projects.Project{}, false
	}
	return saved, true
}

func (s *Server) exportCutList(w http.ResponseWriter, r *http.Request, id string, target interchangeTarget) ([]byte, bool) {
	_, item := s.interchangeItem(w, r, id, target)
	if item == nil {
		return nil, false
	}
	encode := interchange.ExportCSV
	if target.format == "chapters" {
		encode = interchange.ExportChapters
	}
	data, err := encode(item.Segments)
	if err != nil {
		internalError(w, id, err)
		return nil, false
	}
	return data, true
}

func (s *Server) exportInterchange(w http.ResponseWriter, r *http.Request, projectID, id string) {
	target := routeTarget(r, projectID)
	data, ok := s.exportCutList(w, r, id, target)
	if !ok {
		return
	}
	if target.format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.Header().Set("Content-Disposition", `attachment; filename="cutlist.`+target.format+`"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
