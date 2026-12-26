package httpapi

import (
	"net/http"
	"strings"
)

type routeHandler func(*Server, http.ResponseWriter, *http.Request, string, string)
type routeDefinition struct {
	pattern string
	handler routeHandler
}

const (
	previewPattern           = "GET /media/v2/media/{mediaId}/preview"
	exportInterchangePattern = "GET /media/v2/projects/{projectId}/interchange/{format}"
)

func withoutResource(handler func(*Server, http.ResponseWriter, *http.Request, string)) routeHandler {
	return func(s *Server, w http.ResponseWriter, r *http.Request, _ string, id string) { handler(s, w, r, id) }
}

var routeDefinitions = []routeDefinition{
	{"GET /api/v2/media", withoutResource((*Server).listMedia)},
	{"GET /api/v2/media/tree", withoutResource((*Server).browseMedia)},
	{"GET /api/v2/media/status", withoutResource((*Server).mediaStatus)},
	{"POST /api/v2/media/refresh", withoutResource((*Server).refreshMedia)},
	{"POST /api/v2/media/import", withoutResource((*Server).startImport)},
	{"GET /api/v2/media/import/{jobId}", (*Server).getImport},
	{"DELETE /api/v2/media/import/{jobId}", (*Server).cancelImport},
	{"GET /api/v2/media/{mediaId}", (*Server).getMedia},
	{"GET /api/v2/frames/media/{mediaId}", (*Server).frames},
	{"GET /api/v2/export-capabilities/media/{mediaId}", (*Server).getExportCapabilities},
	{previewPattern, (*Server).preview},
	{"GET /media/v2/media/{mediaId}/thumbnails", (*Server).thumbnails},
	{"GET /media/v2/media/{mediaId}/waveform", (*Server).waveform},
	{"POST /api/v2/projects/import", withoutResource((*Server).importProjectFile)},
	{"GET /api/v2/projects", withoutResource((*Server).listProjects)},
	{"GET /api/v2/projects/{projectId}", (*Server).getProject},
	{"PUT /api/v2/projects/{projectId}", (*Server).putProject},
	{"POST /api/v2/projects/{projectId}/exports", (*Server).createExport},
	{"POST /api/v2/projects/{projectId}/exports/preflight", (*Server).preflightExport},
	{"POST /api/v2/projects/{projectId}/interchange/{format}", (*Server).importInterchange},
	{exportInterchangePattern, (*Server).exportInterchange},
	{"POST /api/v2/projects/{projectId}/detections", (*Server).createDetection},
	{"GET /api/v2/jobs/{jobId}", (*Server).getJob},
	{"GET /api/v2/jobs/{jobId}/events", (*Server).streamJob},
	{"DELETE /api/v2/jobs/{jobId}", (*Server).cancelJob},
	{"POST /api/v2/automation", withoutResource((*Server).automation)},
	{"GET /api/v2/destinations", withoutResource((*Server).listDestinations)},
	{"GET /api/v2/settings", withoutResource((*Server).getSettings)},
	{"PUT /api/v2/settings", withoutResource((*Server).putSettings)},
	{"POST /api/v2/settings/media/refresh", withoutResource((*Server).refreshSettings)},
	{"GET /media/v2/jobs/{jobId}/outputs/{position}", (*Server).downloadOutput},
	{"GET /media/v2/batches/{batchId}/download", (*Server).downloadBatch},
	{"GET /api/v2/batches", withoutResource((*Server).listBatches)},
	{"GET /api/v2/batches/{batchId}", (*Server).getBatch},
	{"DELETE /api/v2/batches/{batchId}", (*Server).cancelBatch},
	{"POST /api/v2/jobs/{jobId}/retry", (*Server).retryJob},
	{"GET /api/v2/export-proposals/{proposalId}", (*Server).getExportProposal},
	{"POST /api/v2/export-proposals/{proposalId}/approval", (*Server).approveExportProposal},
	{"GET /api/v2/settings/mcp", withoutResource((*Server).getMCPSettings)},
	{"POST /api/v2/settings/mcp/credentials", withoutResource((*Server).createMCPCredential)},
	{"DELETE /api/v2/settings/mcp/credentials/{credentialId}", (*Server).revokeMCPCredential},
	{"GET /api/v2/batches/{batchId}/events", (*Server).streamBatch},
}

func newRouteMux(server *Server) *http.ServeMux {
	mux := http.NewServeMux()
	for _, definition := range routeDefinitions {
		mux.HandleFunc(definition.pattern, func(w http.ResponseWriter, r *http.Request) {
			resource, valid := routeResource(r)
			if !valid || r.Method == http.MethodHead && definition.pattern != previewPattern {
				notFound(w, RequestIDFromContext(r.Context()))
				return
			}
			if observed, ok := w.(*statusWriter); ok {
				_, observed.route, _ = strings.Cut(definition.pattern, " ")
				if definition.pattern == exportInterchangePattern {
					observed.route = strings.Replace(observed.route, "/media/v2/", "/api/v2/", 1)
				}
			}
			definition.handler(server, w, r, resource, RequestIDFromContext(r.Context()))
		})
	}
	return mux
}

func validInterchangeFormat(format string) bool {
	return format == "csv" || format == "chapters"
}

func routeResource(r *http.Request) (string, bool) {
	var resource string
	for _, field := range []struct {
		key   string
		valid func(string) bool
	}{
		{"mediaId", validMediaID}, {"projectId", validProjectID}, {"jobId", validJobID},
		{"batchId", validBatchID}, {"credentialId", validCredentialID}, {"proposalId", validProposalID},
	} {
		if value := r.PathValue(field.key); value != "" {
			if !field.valid(value) {
				return "", false
			}
			resource = value
		}
	}
	if format := r.PathValue("format"); format != "" && !validInterchangeFormat(format) {
		return "", false
	}
	return resource, true
}
