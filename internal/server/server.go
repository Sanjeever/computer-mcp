package server

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"runtime"

	"github.com/Sanjeever/computer-mcp/internal/desktop"
	"github.com/Sanjeever/computer-mcp/internal/i18n"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type toolFailure struct {
	// Native hit, bounds and coordinate information when available.
	PointContext *desktop.PointContext `json:"point_context,omitempty"`
	// First rejected drag vertex.
	PathIndex       *int          `json:"path_index,omitempty"`
	Code            string        `json:"code"`
	Message         string        `json:"message"`
	Detail          string        `json:"detail,omitempty"`
	Delivery        string        `json:"delivery,omitempty"`
	Timing          *stageTiming  `json:"timing,omitempty"`
	SuggestedRegion *desktop.Rect `json:"suggested_region,omitempty"`
}

func New(version string, c i18n.Catalog, e *Engine) *mcp.Server {
	if e.visual {
		c = maps.Clone(c)
		for _, key := range []string{"instructions", "computer_observe", "computer_act", "computer_run", "space", "act_point", "act_observe_after"} {
			c[key] = c.Text("visual_" + key)
		}
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "computer-mcp", Version: version}, &mcp.ServerOptions{Instructions: c.Text("instructions")})
	register(s, e, c, "computer_status", true, status)
	register(s, e, c, "computer_app", false, app)
	register(s, e, c, "computer_clipboard", false, clipboard)
	if e.visual {
		// Some hosts prefix tools with "computer" and agents omit the
		// repeated prefix when calling the clipboard tool.
		register(s, e, c, "clipboard", false, clipboard)
	}
	register(s, e, c, "computer_run", false, run)
	register(s, e, c, "computer_act", false, act)
	register(s, e, c, "computer_find", true, find)
	register(s, e, c, "computer_window", false, window)
	register(s, e, c, "computer_observe", true, observe)
	return s
}

// NewFull adds the snapshot-bound tools used by earlier clients and fixtures.
func NewFull(version string, c i18n.Catalog, e *Engine) *mcp.Server {
	s := New(version, c, e)
	register(s, e, c, "computer_read", true, readText)
	register(s, e, c, "computer_background", false, background)
	register(s, e, c, "computer_action", false, action)
	register(s, e, c, "computer_click", false, click)
	register(s, e, c, "computer_move", false, move)
	register(s, e, c, "computer_type", false, typeText)
	register(s, e, c, "computer_key", false, key)
	register(s, e, c, "computer_scroll", false, scroll)
	register(s, e, c, "computer_drag", false, drag)
	register(s, e, c, "computer_batch", false, batch)
	register(s, e, c, "computer_wait", true, wait)
	return s
}
func register[A any](s *mcp.Server, e *Engine, c i18n.Catalog, name string, readOnly bool, f func(context.Context, *state, A) response) {
	schema, err := jsonschema.For[A](nil)
	if err != nil {
		panic(err)
	}
	schema.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	if target := schema.Properties["target"]; target != nil {
		target.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	}
	for k, p := range schema.Properties {
		if d, ok := c[k]; ok {
			p.Description = d
		}
	}
	if name == "computer_find" {
		schema.Properties["text"].Description = c.Text("find_text")
	}
	if name == "computer_action" || name == "computer_background" {
		schema.Properties["observe_after"].Description = c.Text("action_observe_after")
		schema.Properties["observe_after"].AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	}
	if name == "computer_clipboard" || name == "clipboard" {
		schema.Properties["action"].Enum = []any{"read", "write"}
		schema.Properties["action"].Description = c.Text("clipboard_action")
		schema.Properties["text"].Description = c.Text("clipboard_text")
	}
	if name == "computer_app" {
		schema.Properties["action"].Enum = []any{"launch", "open_file", "open_url"}
		schema.Properties["action"].Description = c.Text("app_action")
		schema.Properties["wait_for"].Description = c.Text("app_wait")
		schema.Properties["wait_for"].AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
		schema.Properties["observe_after"].Description = c.Text("action_observe_after")
		schema.Properties["observe_after"].AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	}
	if name == "computer_act" || name == "computer_run" {
		step := schema
		if name == "computer_run" {
			repeat := schema.Properties["repeat"]
			repeat.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
			repeat.Properties["until"].AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
			schema.Properties["steps"].Description = c.Text("run_steps")
			step = schema.Properties["steps"].Items
			step.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
			step.Properties["target"].AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
		}
		for key, prop := range step.Properties {
			if d, ok := c["act_"+key]; ok {
				prop.Description = d
			} else if d, ok := c[key]; ok {
				prop.Description = d
			}
		}
		schema.Properties["observe_after"].Description = c.Text("act_observe_after")
		schema.Properties["observe_after"].AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
		for key, prop := range schema.Properties["observe_after"].Properties {
			if d, ok := c["after_"+key]; ok {
				prop.Description = d
			} else if d, ok := c[key]; ok {
				prop.Description = d
			}
		}
	}
	if name == "computer_action" {
		schema.Properties["action"].Enum = []any{"invoke", "set_value", "check", "uncheck", "select", "expand", "collapse", "legacy_invoke", "focus", "scroll_into_view", "set_range", "legacy_select", "legacy_set_value"}
		schema.Properties["action"].Description = c.Text("element_action")
	}
	if name == "computer_batch" {
		after := schema.Properties["observe_after"]
		for _, object := range []*jsonschema.Schema{schema.Properties["steps"].Items, after, after.Properties["wait_for"]} {
			object.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
		}
	}
	mcp.AddTool(s, &mcp.Tool{Name: name, Description: c.Text(name), InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}}, func(ctx context.Context, _ *mcp.CallToolRequest, a A) (*mcp.CallToolResult, any, error) {
		r := e.call(ctx, name, func(ctx context.Context, s *state) response { return f(ctx, s, a) })
		batch, isBatch := r.value.(batchResult)
		if r.err != nil {
			code, detail := errorCode(r.err)
			message := c.Text(code)
			if readOnly && (code == "timeout" || code == "canceled") {
				message = c.Text(code + "_read_only")
			}
			if runtime.GOOS == "windows" && code == "target_obscured" {
				message = c.Text("target_obscured_windows")
			}
			v := toolFailure{Code: code, Message: message, Detail: detail, Timing: r.timing}
			var native *desktop.Error
			if errors.As(r.err, &native) {
				v.PointContext, v.PathIndex = native.PointContext, native.PathIndex
				v.SuggestedRegion = native.SuggestedRegion
				if code == "invalid_argument" && v.PointContext != nil {
					v.Message = c.Text("point_outside_window")
				}
				if code == "target_obscured" && v.SuggestedRegion != nil {
					v.Message = c.Text("inspect_overlay")
				}
			}
			if name == "computer_action" || name == "computer_background" || name == "computer_clipboard" || name == "clipboard" || name == "computer_app" {
				v.Delivery = "not_delivered"
				if receipt, ok := r.value.(actionResult); ok {
					v.Delivery = receipt.Delivery
				}
			}
			if !isBatch {
				data, _ := json.Marshal(v)
				return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
			}
			batch.Failure = &v
		}
		var transitionImage []byte
		if v, ok := r.value.(actionResult); ok && v.observationErr != nil {
			code, detail := errorCode(v.observationErr)
			v.ObservationError = &toolFailure{Code: code, Message: c.Text("action_observation_failed"), Detail: detail, Timing: r.timing}
			r.value = v
		}
		if v, ok := r.value.(mouseObservationResult); ok {
			if v.err != nil {
				v.ObservationError = observationFailure(c, v.err, r.timing, v.suggestedRegion)
			}
			if v.transitionErr != nil {
				code, detail := errorCode(v.transitionErr)
				v.TransitionError = &toolFailure{Code: code, Message: c.Text("input_transition_failed"), Detail: detail, Timing: r.timing}
			}
			transitionImage = v.transitionImage
			r.value = v
		}
		if isBatch {
			if batch.observationErr != nil {
				batch.ObservationError = observationFailure(c, batch.observationErr, r.timing, batch.suggestedRegion)
			}
			r.value = batch
		}
		data, err := json.Marshal(r.value)
		if err != nil {
			return nil, nil, err
		}
		result := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}
		for _, step := range batch.Steps {
			if len(step.image) > 0 {
				result.Content = append(result.Content, &mcp.ImageContent{Data: step.image, MIMEType: "image/jpeg"})
			}
		}
		if len(r.image) > 0 {
			result.Content = append(result.Content, &mcp.ImageContent{Data: r.image, MIMEType: "image/jpeg"})
		}
		if len(r.original) > 0 {
			result.Content = append(result.Content, &mcp.ImageContent{Data: r.original, MIMEType: "image/jpeg"})
		}
		if len(transitionImage) > 0 {
			result.Content = append(result.Content, &mcp.ImageContent{Data: transitionImage, MIMEType: "image/jpeg"})
		}
		if r.err != nil {
			result.IsError = true
			result.StructuredContent = r.value
			return result, nil, nil
		}
		return result, r.value, nil
	})
}

func observationFailure(c i18n.Catalog, err error, timing *stageTiming, region *desktop.Rect) *toolFailure {
	code, detail := errorCode(err)
	return &toolFailure{Code: code, Message: c.Text("input_observation_failed"), Detail: detail, Timing: timing, SuggestedRegion: region}
}
