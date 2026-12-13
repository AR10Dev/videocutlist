package httpapi

import (
	"net/url"
	"regexp"
	"strings"
)

var (
	mediaIDPattern      = regexp.MustCompile(`^m_[A-Za-z0-9_-]{43}$`)
	folderIDPattern     = regexp.MustCompile(`^f_[A-Za-z0-9_-]{43}$`)
	projectIDPattern    = regexp.MustCompile(`^p_[A-Za-z0-9_-]{12,64}$`)
	jobIDPattern        = regexp.MustCompile(`^j_[A-Za-z0-9_-]{12,64}$`)
	batchIDPattern      = regexp.MustCompile(`^b_[A-Za-z0-9_-]{12,64}$`)
	credentialIDPattern = regexp.MustCompile(`^c_[A-Za-z0-9_-]{12,64}$`)
	proposalIDPattern   = regexp.MustCompile(`^ep_[A-Za-z0-9_-]{12,64}$`)
)

func validMediaID(value string) bool      { return mediaIDPattern.MatchString(value) }
func validFolderID(value string) bool     { return folderIDPattern.MatchString(value) }
func validProjectID(value string) bool    { return projectIDPattern.MatchString(value) }
func validJobID(value string) bool        { return jobIDPattern.MatchString(value) }
func validBatchID(value string) bool      { return batchIDPattern.MatchString(value) }
func validCredentialID(value string) bool { return credentialIDPattern.MatchString(value) }
func validProposalID(value string) bool   { return proposalIDPattern.MatchString(value) }

func validRoutePath(path string) bool {
	if !strings.HasPrefix(path, "/api/v2/") && !strings.HasPrefix(path, "/media/v2/") {
		return false
	}
	for part := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded == "" || decoded == "." || decoded == ".." || strings.ContainsAny(decoded, "/\\") {
			return false
		}
	}
	return true
}
