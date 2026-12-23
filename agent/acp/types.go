// Package acp implements a minimal, dependency-free JSON-RPC 2.0 client
// for the Agent Client Protocol (ACP) spoken by `agy acp --stdio`.
package acp

import (
	"encoding/json"
	"errors"
)

// ProtocolVersion is the ACP major protocol version negotiated during initialize.
const ProtocolVersion = 1

// ErrLoadUnsupported is returned by LoadSession when the agent did not advertise loadSession capability.
var ErrLoadUnsupported = errors.New("acp: agent does not advertise loadSession capability")

// ErrClosed is returned when calling methods on a closed Client.
var ErrClosed = errors.New("acp: client is closed")

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError represents a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// ClientInfo identifies the ACP client during initialize.
type ClientInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

// ClientCapabilities declares features supported by this ACP client.
type ClientCapabilities struct {
	FS       *FSCapabilities `json:"fs,omitempty"`
	Terminal bool            `json:"terminal,omitempty"`
}

// FSCapabilities declares filesystem capabilities exposed by the client.
type FSCapabilities struct {
	ReadTextFile  bool `json:"readTextFile,omitempty"`
	WriteTextFile bool `json:"writeTextFile,omitempty"`
}

// InitializeParams is sent with the `initialize` request.
type InitializeParams struct {
	ProtocolVersion    int                `json:"protocolVersion"`
	ClientCapabilities ClientCapabilities `json:"clientCapabilities,omitempty"`
	ClientInfo         *ClientInfo        `json:"clientInfo,omitempty"`
}

// AgentCapabilities describes capabilities returned by the ACP agent.
type AgentCapabilities struct {
	LoadSession bool `json:"loadSession,omitempty"`
}

// AgentInfo identifies the ACP agent.
type AgentInfo struct {
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Version string `json:"version,omitempty"`
}

// InitializeResult is returned from `initialize`.
type InitializeResult struct {
	ProtocolVersion   int               `json:"protocolVersion"`
	AgentCapabilities AgentCapabilities `json:"agentCapabilities,omitempty"`
	AgentInfo         *AgentInfo        `json:"agentInfo,omitempty"`
}

// MCPServerConfig describes an MCP server passed in session/new or session/load.
type MCPServerConfig struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// SessionNewParams is sent with `session/new`.
type SessionNewParams struct {
	CWD        string            `json:"cwd"`
	MCPServers []MCPServerConfig `json:"mcpServers"`
}

// SessionLoadParams is sent with `session/load`.
type SessionLoadParams struct {
	SessionID  string            `json:"sessionId"`
	CWD        string            `json:"cwd"`
	MCPServers []MCPServerConfig `json:"mcpServers"`
}

// ModeInfo describes an available execution mode on a session.
type ModeInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ModeState tracks the available and active execution modes for a session.
type ModeState struct {
	CurrentModeID  string     `json:"currentModeId"`
	AvailableModes []ModeInfo `json:"availableModes,omitempty"`
}

// ConfigSelectOption describes a single selectable value for a SessionConfigOption.
type ConfigSelectOption struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// SessionConfigOption describes a configurable selector (model, effort, mode, etc.).
type SessionConfigOption struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Description  string               `json:"description,omitempty"`
	Category     string               `json:"category,omitempty"`
	Type         string               `json:"type,omitempty"`
	CurrentValue string               `json:"currentValue,omitempty"`
	Options      []ConfigSelectOption `json:"options,omitempty"`
}

// SessionNewResult is returned from `session/new`.
type SessionNewResult struct {
	SessionID     string                `json:"sessionId"`
	Modes         *ModeState            `json:"modes,omitempty"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

// SessionLoadResult is returned from `session/load`.
type SessionLoadResult struct {
	SessionID     string                `json:"sessionId,omitempty"`
	Modes         *ModeState            `json:"modes,omitempty"`
	ConfigOptions []SessionConfigOption `json:"configOptions,omitempty"`
}

// CommandInput describes optional input hint for a slash command.
type CommandInput struct {
	Hint string `json:"hint,omitempty"`
}

// CommandInfo describes an available slash command advertised by the agent.
type CommandInfo struct {
	Name        string        `json:"name"`
	Description string        `json:"description,omitempty"`
	Input       *CommandInput `json:"input,omitempty"`
}

// ContentBlock represents an ACP content block inside prompts or updates.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// SessionPromptParams is sent with `session/prompt`.
type SessionPromptParams struct {
	SessionID string         `json:"sessionId"`
	Prompt    []ContentBlock `json:"prompt"`
}

// SessionPromptResult is returned when a `session/prompt` turn completes.
type SessionPromptResult struct {
	StopReason string `json:"stopReason,omitempty"`
}

// SessionUpdateParams is the params payload of a `session/update` notification.
type SessionUpdateParams struct {
	SessionID string        `json:"sessionId"`
	Update    SessionUpdate `json:"update"`
}

// SessionUpdate holds the union fields of an ACP session update.
// Content is RawMessage because message/thought chunks send an object while
// tool_call_update sends an array of content items.
type SessionUpdate struct {
	SessionUpdate     string                `json:"sessionUpdate"`
	Content           json.RawMessage       `json:"content,omitempty"`
	ToolCallID        string                `json:"toolCallId,omitempty"`
	Title             string                `json:"title,omitempty"`
	Kind              string                `json:"kind,omitempty"`
	Status            string                `json:"status,omitempty"`
	AvailableCommands []CommandInfo         `json:"availableCommands,omitempty"`
	CurrentModeID     string                `json:"currentModeId,omitempty"`
	ConfigOptions     []SessionConfigOption `json:"configOptions,omitempty"`
}

// PermissionOption describes one user choice inside `session/request_permission`.
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind,omitempty"` // allow_once, allow_always, reject_once, reject_always
}

// PermissionToolCall summarizes the tool call requesting permission.
type PermissionToolCall struct {
	ToolCallID string `json:"toolCallId,omitempty"`
	Title      string `json:"title,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Status     string `json:"status,omitempty"`
}

// PermissionRequestParams is sent by the agent with `session/request_permission`.
type PermissionRequestParams struct {
	SessionID string             `json:"sessionId"`
	ToolCall  PermissionToolCall `json:"toolCall"`
	Options   []PermissionOption `json:"options"`
}

// PermissionOutcome encodes the client's response to `session/request_permission`.
type PermissionOutcome struct {
	Outcome  string `json:"outcome"` // "selected" | "cancelled"
	OptionID string `json:"optionId,omitempty"`
}

// PermissionResult wraps PermissionOutcome as the RPC result payload.
type PermissionResult struct {
	Outcome PermissionOutcome `json:"outcome"`
}

// UpdateKind enumerates high-level streaming events emitted to callers.
type UpdateKind string

const (
	UpdateText     UpdateKind = "text"
	UpdateThought  UpdateKind = "thought"
	UpdateToolCall UpdateKind = "tool_call"
	UpdateCommands UpdateKind = "commands"
	UpdateMode     UpdateKind = "mode"
	UpdateConfig   UpdateKind = "config"
)

// UpdateEvent is a normalized event produced from a `session/update` notification.
type UpdateEvent struct {
	SessionID     string
	Kind          UpdateKind
	Text          string
	ToolCallID    string
	ToolTitle     string
	ToolStatus    string
	Commands      []CommandInfo
	CurrentModeID string
	ConfigOptions []SessionConfigOption
}
