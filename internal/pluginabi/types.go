package pluginabi

import "encoding/json"

const (
	ABIVersion              uint32 = 1
	SchemaVersion           uint32 = 10
	MethodPluginRegister           = "plugin.register"
	MethodPluginQuiesce            = "plugin.quiesce"
	MethodPluginReconfigure        = "plugin.reconfigure"
	MethodPluginShutdown           = "plugin.shutdown"
	MethodModelStatic              = "model.static"
	MethodModelForAuth             = "model.for_auth"

	MethodAuthIdentifier        = "auth.identifier"
	MethodAuthParse             = "auth.parse"
	MethodAuthLoginStart        = "auth.login.start"
	MethodAuthLoginPoll         = "auth.login.poll"
	MethodAuthRefresh           = "auth.refresh"
	MethodExecutorIdentifier    = "executor.identifier"
	MethodExecutorExecute       = "executor.execute"
	MethodExecutorExecuteStream = "executor.execute_stream"
	MethodExecutorCountTokens   = "executor.count_tokens"
	MethodQuotaIdentifier       = "quota.identifier"
	MethodQuotaDescribe         = "quota.describe"
	MethodQuotaFetch            = "quota.fetch"
	MethodHostStreamEmit        = "host.stream.emit"
	MethodHostStreamClose       = "host.stream.close"
)

type Envelope struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

type Error struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable,omitempty"`
	// HTTPStatus is the HTTP status code (e.g. 401, 403, 429) to surface to the client.
	// When omitted or 0, CPA defaults to HTTP 500 (internal_server_error).
	HTTPStatus int `json:"http_status,omitempty"`
	// RetryAfterSeconds carries upstream retry guidance for cooldown and response headers.
	// It is an optional hint. Schema-version agreement does not negotiate support for
	// this field, and older hosts silently ignore it, so plugins must not depend on it
	// for correctness. The same pair is accepted as error_detail on host.stream.emit
	// and host.stream.close.
	RetryAfterSeconds int `json:"retry_after_seconds,omitempty"`
}

// Error implements the error interface for Error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// StatusCode returns the HTTP status code embedded in the Error, or 0 if unset.
func (e *Error) StatusCode() int {
	if e == nil {
		return 0
	}
	return e.HTTPStatus
}

// NewError creates an Error instance with an optional HTTP status code.
func NewError(code, message string, httpStatus ...int) *Error {
	status := 0
	if len(httpStatus) > 0 {
		status = httpStatus[0]
	}
	return &Error{
		Code:       code,
		Message:    message,
		HTTPStatus: status,
	}
}

// NewErrorEnvelope serializes a failed RPC Envelope containing an Error with an optional HTTP status code.
func NewErrorEnvelope(code, message string, httpStatus ...int) ([]byte, error) {
	return json.Marshal(Envelope{
		OK:    false,
		Error: NewError(code, message, httpStatus...),
	})
}
