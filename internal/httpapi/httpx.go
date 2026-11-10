package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"io"
	"log"
	"net/http"

	"videocutlist/internal/httpapi/transport"
)

const MaxJSONBody = 1 << 20

var httpx boundary

type boundary struct{}

func closeResponseBody(logger *log.Logger, resource string, closer io.Closer) {
	if err := closer.Close(); err != nil && logger != nil {
		data, _ := json.Marshal(map[string]string{"error_category": "response_cleanup", "resource": resource})
		logger.Print(string(data))
	}
}

func (boundary) Error(w http.ResponseWriter, status int, code, message, requestID string) {
	Error(w, status, code, message, requestID)
}
func (boundary) WriteJSON(w http.ResponseWriter, status int, value any) { WriteJSON(w, status, value) }
func (boundary) ReadJSON(r *http.Request, destination any) error        { return ReadJSON(r, destination) }

type requestIDKey struct{}

func RequestIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

func RequestID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "request-id-unavailable"
	}
	return hex.EncodeToString(value[:])
}

func WriteJSON(writer http.ResponseWriter, status int, value any) {
	data, err := json.Marshal(value)
	if err != nil {
		Error(writer, http.StatusInternalServerError, "response_encoding_failed", "Response could not be encoded.", "")
		return
	}
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	_, _ = writer.Write(append(data, '\n'))
}

func Error(writer http.ResponseWriter, status int, code, message, requestID string) {
	if observed, ok := writer.(*statusWriter); ok {
		observed.errorCode = code
	}
	response := transport.Error{}
	response.Error.Code = code
	response.Error.Message = message
	response.Error.RequestId = requestID
	WriteJSON(writer, status, response)
}

func ReadJSON(request *http.Request, destination any) (err error) {
	defer func() {
		if closeErr := request.Body.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	if request.ContentLength > MaxJSONBody {
		return errors.New("request body exceeds limit")
	}
	data, err := io.ReadAll(io.LimitReader(request.Body, MaxJSONBody+1))
	if err != nil {
		return err
	}
	if len(data) > MaxJSONBody {
		return errors.New("request body exceeds limit")
	}
	return json.Unmarshal(data, destination, json.RejectUnknownMembers(true))
}
