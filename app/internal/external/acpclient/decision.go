package acpclient

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/coder/acp-go-sdk"
)

// Decision field kinds the Owner can answer.
const (
	DecisionSingle  = "single"
	DecisionMulti   = "multi"
	DecisionText    = "text"
	DecisionBoolean = "boolean"
	DecisionNumber  = "number"
)

// Decision actions an answer can carry.
const (
	DecisionAccept  = "accept"
	DecisionDecline = "decline"
)

const customSuffix = "_custom"

var errUnsupportedForm = errors.New("the adapter asked for a form this desktop cannot show")

// DecisionOption is one choice the adapter offered for a field, unchanged.
type DecisionOption struct {
	Value       string `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// DecisionCustom is the free-text companion of a choice field, where the
// Owner writes an answer the options did not offer.
type DecisionCustom struct {
	Key         string `json:"key"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// DecisionField is one question of a form the adapter asked.
type DecisionField struct {
	Key         string           `json:"key"`
	Title       string           `json:"title,omitempty"`
	Description string           `json:"description,omitempty"`
	Kind        string           `json:"kind"`
	Options     []DecisionOption `json:"options,omitempty"`
	Required    bool             `json:"required,omitempty"`
	Custom      *DecisionCustom  `json:"custom,omitempty"`
	Default     []string         `json:"default,omitempty"`
	// Min and Max bound the number of choices of a multi field, the length of
	// a text field, or the value of a number field.
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Integer bool     `json:"integer,omitempty"`
}

// DecisionRequest is a live adapter form waiting for the Owner.
type DecisionRequest struct {
	ID        string          `json:"id"`
	Title     string          `json:"title,omitempty"`
	Message   string          `json:"message"`
	Fields    []DecisionField `json:"fields"`
	ExpiresAt time.Time       `json:"expires_at"`
	// Confirm says that accepting approves what Message describes: Antra
	// asks, not the agent, and there is nothing to fill (see Pool.Confirm).
	Confirm bool `json:"confirm,omitempty"`
}

// DecisionResolution reports how a form ended. Action is set only when the
// Owner answered.
type DecisionResolution struct {
	ID      string `json:"id"`
	Outcome string `json:"outcome"`
	Action  string `json:"action,omitempty"`
	Confirm bool   `json:"confirm,omitempty"`
}

// Approved reports whether the Owner answered with accept. Every other end,
// such as a timeout or a stopped turn, approves nothing.
func (r DecisionResolution) Approved() bool {
	return r.Outcome == ApprovalSelected && r.Action == DecisionAccept
}

// DecisionAnswer is the Owner's reply: accept with the values of the fields
// they filled, or decline. Every value is text: a boolean is "true" or
// "false", a number its decimal form, a multi field one entry per choice.
type DecisionAnswer struct {
	Action string              `json:"action"`
	Values map[string][]string `json:"values,omitempty"`
}

// decisionForm is the parsed schema of one adapter form. fields keeps the
// questions in display order; allowed holds every key an answer may name.
type decisionForm struct {
	title   string
	confirm bool
	fields  []DecisionField
	allowed map[string]bool
}

func newDecisionForm(schema acp.UnstableElicitationSchema) (*decisionForm, error) {
	required := make(map[string]bool, len(schema.Required))
	for _, key := range schema.Required {
		required[key] = true
	}
	keys := make([]string, 0, len(schema.Properties))
	for key := range schema.Properties {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return naturalLess(keys[i], keys[j]) })
	parsed := make(map[string]DecisionField, len(keys))
	for _, key := range keys {
		field, err := parseField(key, schema.Properties[key])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		field.Required = required[key]
		parsed[key] = field
	}
	form := &decisionForm{allowed: map[string]bool{}}
	if schema.Title != nil {
		form.title = *schema.Title
	}
	companions := map[string]DecisionField{}
	for _, key := range keys {
		owner := strings.TrimSuffix(key, customSuffix)
		if owner == key {
			continue
		}
		if choice, ok := parsed[owner]; ok && (choice.Kind == DecisionSingle || choice.Kind == DecisionMulti) && parsed[key].Kind == DecisionText {
			companions[key] = parsed[key]
		}
	}
	for _, key := range keys {
		if _, companion := companions[key]; companion {
			continue
		}
		field := parsed[key]
		if extra, ok := companions[key+customSuffix]; ok {
			field.Custom = &DecisionCustom{Key: extra.Key, Title: extra.Title, Description: extra.Description}
		}
		form.fields = append(form.fields, field)
	}
	for _, field := range form.fields {
		form.allowed[field.Key] = true
		if field.Custom != nil {
			form.allowed[field.Custom.Key] = true
		}
	}
	return form, nil
}

func parseField(key string, raw any) (DecisionField, error) {
	property, ok := raw.(map[string]any)
	if !ok {
		return DecisionField{}, errUnsupportedForm
	}
	field := DecisionField{Key: key, Title: text(property["title"]), Description: text(property["description"])}
	switch text(property["type"]) {
	case "string":
		options, err := parseOptions(property)
		if err != nil {
			return field, err
		}
		field.Options = options
		field.Kind = DecisionText
		if len(options) > 0 {
			field.Kind = DecisionSingle
		} else {
			field.Min, field.Max = number(property["minLength"]), number(property["maxLength"])
		}
		if value, ok := property["default"].(string); ok && value != "" {
			field.Default = []string{value}
		}
	case "array":
		items, ok := property["items"].(map[string]any)
		if !ok {
			return field, errUnsupportedForm
		}
		options, err := parseOptions(items)
		if err != nil || len(options) == 0 {
			return field, errUnsupportedForm
		}
		field.Kind, field.Options = DecisionMulti, options
		field.Min, field.Max = number(property["minItems"]), number(property["maxItems"])
		if values, ok := property["default"].([]any); ok {
			for _, value := range values {
				if item, ok := value.(string); ok {
					field.Default = append(field.Default, item)
				}
			}
		}
	case "boolean":
		field.Kind = DecisionBoolean
		if value, ok := property["default"].(bool); ok {
			field.Default = []string{strconv.FormatBool(value)}
		}
	case "number", "integer":
		field.Kind = DecisionNumber
		field.Integer = text(property["type"]) == "integer"
		field.Min, field.Max = number(property["minimum"]), number(property["maximum"])
		if value := number(property["default"]); value != nil {
			field.Default = []string{strconv.FormatFloat(*value, 'f', -1, 64)}
		}
	default:
		return field, errUnsupportedForm
	}
	return field, nil
}

// parseOptions reads the choices of a string or array-item schema, from
// oneOf/anyOf entries with a title or from a plain enum.
func parseOptions(schema map[string]any) ([]DecisionOption, error) {
	var options []DecisionOption
	for _, name := range []string{"oneOf", "anyOf"} {
		entries, ok := schema[name].([]any)
		if !ok {
			continue
		}
		for _, entry := range entries {
			item, ok := entry.(map[string]any)
			value, isText := item["const"].(string)
			if !ok || !isText {
				return nil, errUnsupportedForm
			}
			label := text(item["title"])
			if label == "" {
				label = value
			}
			options = append(options, DecisionOption{Value: value, Label: label, Description: text(item["description"])})
		}
		return options, nil
	}
	if values, ok := schema["enum"].([]any); ok {
		names, _ := schema["enumNames"].([]any)
		for i, entry := range values {
			value, isText := entry.(string)
			if !isText {
				return nil, errUnsupportedForm
			}
			label := value
			if i < len(names) && text(names[i]) != "" {
				label = text(names[i])
			}
			options = append(options, DecisionOption{Value: value, Label: label})
		}
	}
	return options, nil
}

func text(value any) string {
	s, _ := value.(string)
	return s
}

func number(value any) *float64 {
	switch v := value.(type) {
	case float64:
		return &v
	case int:
		f := float64(v)
		return &f
	case int64:
		f := float64(v)
		return &f
	}
	return nil
}

// naturalLess orders keys so that question_2 comes before question_10; the
// protocol delivers properties unordered.
func naturalLess(a, b string) bool {
	for a != "" && b != "" {
		ad, bd := unicode.IsDigit(rune(a[0])), unicode.IsDigit(rune(b[0]))
		if ad && bd {
			an, ar := leadingNumber(a)
			bn, br := leadingNumber(b)
			if an != bn {
				return an < bn
			}
			a, b = ar, br
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

func leadingNumber(s string) (int, string) {
	end := 0
	for end < len(s) && unicode.IsDigit(rune(s[end])) {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n, s[end:]
}

func (f *decisionForm) request(id, message string, expires time.Time) *DecisionRequest {
	return &DecisionRequest{
		ID:        id,
		Title:     f.title,
		Message:   message,
		Fields:    f.fields,
		ExpiresAt: expires,
		Confirm:   f.confirm,
	}
}

// check refuses an answer the adapter could not use: another kind of answer,
// a value that was not offered, or a missing required field. A decline needs
// no values.
func (f *decisionForm) check(answer any) error {
	reply, ok := answer.(DecisionAnswer)
	if !ok {
		return ErrDecisionAnswer
	}
	switch reply.Action {
	case DecisionDecline:
		return nil
	case DecisionAccept:
	default:
		return fmt.Errorf("%w: unknown action", ErrDecisionAnswer)
	}
	for key := range reply.Values {
		if !f.allowed[key] {
			return fmt.Errorf("%w: unknown field %q", ErrDecisionAnswer, key)
		}
	}
	for i := range f.fields {
		field := &f.fields[i]
		if err := checkField(field, reply.Values); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrDecisionAnswer, field.Key, err)
		}
	}
	return nil
}

func checkField(field *DecisionField, values map[string][]string) error {
	given := filled(values[field.Key])
	var written string
	if field.Custom != nil {
		extra := filled(values[field.Custom.Key])
		if len(extra) > 1 {
			return errors.New("one custom answer allowed")
		}
		if len(extra) == 1 {
			written = strings.TrimSpace(extra[0])
		}
	}
	if len(given) == 0 && written == "" {
		if field.Required {
			return errors.New("an answer is required")
		}
		return nil
	}
	switch field.Kind {
	case DecisionSingle, DecisionMulti:
		if field.Kind == DecisionSingle && len(given) > 1 {
			return errors.New("one choice allowed")
		}
		seen := map[string]bool{}
		for _, value := range given {
			if seen[value] || !slices.ContainsFunc(field.Options, func(o DecisionOption) bool { return o.Value == value }) {
				return fmt.Errorf("%q was not offered", value)
			}
			seen[value] = true
		}
		if field.Kind == DecisionMulti {
			count := float64(len(given))
			if written != "" {
				count++
			}
			return within(field, count)
		}
	case DecisionText:
		if len(given) != 1 {
			return errors.New("one text value allowed")
		}
		return within(field, float64(len([]rune(given[0]))))
	case DecisionBoolean:
		if len(given) != 1 || (given[0] != "true" && given[0] != "false") {
			return errors.New("true or false expected")
		}
	case DecisionNumber:
		if len(given) != 1 {
			return errors.New("one number allowed")
		}
		value, err := strconv.ParseFloat(strings.TrimSpace(given[0]), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return errors.New("a number is expected")
		}
		if field.Integer && value != float64(int64(value)) {
			return errors.New("a whole number is expected")
		}
		return within(field, value)
	}
	return nil
}

// filled drops the blank entries a form leaves for fields the Owner did not
// answer, so an empty box is "no answer" rather than an empty answer.
func filled(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}

func within(field *DecisionField, value float64) error {
	if field.Min != nil && value < *field.Min {
		return fmt.Errorf("at least %v expected", *field.Min)
	}
	if field.Max != nil && value > *field.Max {
		return fmt.Errorf("at most %v expected", *field.Max)
	}
	return nil
}

// content turns a checked accept answer into the object the schema
// described: a string for a single choice or text, a list for a multi
// choice, a bool, or a number. Fields the Owner left empty are omitted.
func (f *decisionForm) content(reply DecisionAnswer) map[string]any {
	content := map[string]any{}
	for i := range f.fields {
		field := &f.fields[i]
		given := filled(reply.Values[field.Key])
		if len(given) > 0 {
			switch field.Kind {
			case DecisionMulti:
				content[field.Key] = slices.Clone(given)
			case DecisionBoolean:
				content[field.Key] = given[0] == "true"
			case DecisionNumber:
				value, _ := strconv.ParseFloat(strings.TrimSpace(given[0]), 64)
				if field.Integer {
					content[field.Key] = int64(value)
				} else {
					content[field.Key] = value
				}
			default:
				content[field.Key] = given[0]
			}
		}
		if field.Custom != nil {
			if extra := filled(reply.Values[field.Custom.Key]); len(extra) == 1 {
				content[field.Custom.Key] = strings.TrimSpace(extra[0])
			}
		}
	}
	return content
}

// UnstableCreateElicitation shows an adapter form to the Owner and waits for
// the answer under the same rules as a permission request: only the live
// turn's conversation answers, and a stop, timeout or disconnect cancels it.
// A form this desktop cannot show, or one with no live turn to ask, is
// cancelled, never answered on the Owner's behalf.
func (c *desktopACPClient) UnstableCreateElicitation(ctx context.Context, req acp.UnstableCreateElicitationRequest) (acp.UnstableCreateElicitationResponse, error) {
	cancelled := acp.UnstableCreateElicitationResponse{Cancel: &acp.UnstableCreateElicitationCancel{Action: "cancel"}}
	if req.Form == nil {
		return cancelled, nil
	}
	form, err := newDecisionForm(req.Form.RequestedSchema)
	if err != nil {
		return cancelled, nil
	}
	resolution, reply := c.ask(ctx, form, req.Form.Message)
	if resolution.Approved() {
		return acp.UnstableCreateElicitationResponse{Accept: &acp.UnstableCreateElicitationAccept{Action: "accept", Content: form.content(reply)}}, nil
	}
	if resolution.Action == DecisionDecline {
		return acp.UnstableCreateElicitationResponse{Decline: &acp.UnstableCreateElicitationDecline{Action: "decline"}}, nil
	}
	return cancelled, nil
}

// ask shows a form in the live turn and waits until it is answered or ends
// another way. A turn that cannot ask the Owner ends it as unattended.
func (c *desktopACPClient) ask(ctx context.Context, form *decisionForm, message string) (DecisionResolution, DecisionAnswer) {
	ex, ok := c.open("", form.check, func(id string, expires time.Time) Update {
		return Update{Decision: form.request(id, message, expires)}
	})
	if !ok {
		return DecisionResolution{Outcome: ApprovalUnattended, Confirm: form.confirm}, DecisionAnswer{}
	}
	outcome, answer := c.await(ctx, ex)
	resolution := DecisionResolution{ID: ex.id, Outcome: outcome, Confirm: form.confirm}
	reply, answered := answer.(DecisionAnswer)
	if outcome == ApprovalSelected && answered {
		resolution.Action = reply.Action
	}
	c.settle(ex, PermissionResolution{ID: ex.id, Outcome: outcome, OptionKind: resolution.Action}, Update{DecisionResolved: &resolution})
	return resolution, reply
}

// Confirm asks the Owner to approve what message describes, as a Decision
// form without fields in the turn running in scope. It follows the rules of
// every form: only that conversation answers, once, and a stop, timeout or
// disconnect approves nothing.
func (p *Pool) Confirm(ctx context.Context, scope, title, message string) (DecisionResolution, error) {
	p.mu.Lock()
	turn := p.live[scope]
	if scope == "" || turn == nil || turn.closed {
		p.mu.Unlock()
		return DecisionResolution{}, ErrNoLiveTurn
	}
	client := turn.session.client
	p.mu.Unlock()
	resolution, _ := client.ask(ctx, &decisionForm{title: title, confirm: true}, message)
	return resolution, nil
}

// UnstableCompleteElicitation ignores URL-flow completions: this desktop only
// shows forms.
func (c *desktopACPClient) UnstableCompleteElicitation(context.Context, acp.UnstableCompleteElicitationNotification) error {
	return nil
}

// clientCapabilities tells the adapter this desktop can show forms, which is
// what lets a native agent ask the Owner a question.
var clientCapabilities = acp.ClientCapabilities{
	Elicitation: &acp.ElicitationCapabilities{Form: &acp.ElicitationFormCapabilities{}},
}
