package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/D2LE2/norix/control-plane/internal/db"
)

type assistantTool struct {
	about   string
	fields  map[string]any
	needs   []string
	changes bool
	run     func(assistantCall, assistantArgs) (any, error)
}

type assistantArgs struct {
	App, Project, Environment, Name, Image string
	Lines, Port, Replicas                  int32

	Sandbox, Template, Command, Path, Content string
	Minutes, Seconds                          int32
	Allow                                     []string
	Model, Label, Checkpoint, Session         string
	Code, Language                            string
	Repository, Ref, Title, Description       string
	Batch                                     string
	Inputs                                    []string
	Together, After                           int32
	Actions                                   []assistantInput
}

func text(about string) map[string]any { return map[string]any{"type": "string", "description": about} }
func number(about string, least, most int) map[string]any {
	return map[string]any{"type": "integer", "description": about, "minimum": least, "maximum": most}
}

// ofApp adds the fields that find one app.
func ofApp(more map[string]any) map[string]any {
	fields := map[string]any{
		"app":         text("Name of the app, as the person says it"),
		"project":     text("Project of the app, only if the name is in several"),
		"environment": text("Environment of the app, only if the name is in several"),
	}
	for name, field := range more {
		fields[name] = field
	}
	return fields
}

var assistantTools map[string]assistantTool

func init() { // not a literal: the tools call functions that use the map
	assistantTools = map[string]assistantTool{
		"norix_list": {
			about: "List the apps, Compose apps and databases of every project, with their environment, status, last error, server, and the processor (percent of the server) and memory that each one uses now. " +
				"An app is down if its status is failed or unready, or if its server is offline.",
			fields: map[string]any{"project": text("Only this project"), "environment": text("Only this environment")},
			run:    assistantCall.list,
		},
		"norix_servers": {about: "List the servers and say if each one is online.", run: assistantCall.servers},
		"norix_status": {
			about:  "Status of one app, Compose app or database, by its name, and what it uses now.",
			fields: ofApp(nil), needs: []string{"app"},
			run: func(call assistantCall, args assistantArgs) (any, error) { return call.find(args) },
		},
		"norix_logs": {
			about:  "Last lines that an app wrote.",
			fields: ofApp(map[string]any{"lines": number("How many lines, 100 if it is not given", 1, 1000)}), needs: []string{"app"},
			run: assistantCall.logs,
		},
		"norix_deploy": {
			about:  "Deploy an app that exists. An app from Git is built again from its branch. An app from an image can change to another image.",
			fields: ofApp(map[string]any{"image": text("New image, only for an app from an image")}), needs: []string{"app"}, changes: true,
			run: assistantCall.deploy,
		},
		"norix_create": {
			about: "Create an app from a container image and deploy it.",
			fields: map[string]any{
				"name": text("Name of the new app"), "image": text("Container image, such as nginx:alpine"),
				"project": text("Project, needed if there are several"), "environment": text("Environment, Production if it is not given"),
				"port": number("Port where the app listens, 80 if it is not given", 1, 65535),
			},
			needs: []string{"name", "image"}, changes: true, run: assistantCall.create,
		},
		"norix_rollback": {
			about:  "Put back the previous version of an app.",
			fields: ofApp(nil), needs: []string{"app"}, changes: true, run: assistantCall.rollback,
		},
		"norix_scale": {
			about:  "Change how many replicas an app has.",
			fields: ofApp(map[string]any{"replicas": number("How many replicas", 1, 100)}), needs: []string{"app", "replicas"}, changes: true,
			run: assistantCall.scale,
		},
		"norix_idle": {
			about: "Stop an app when nobody visits it, and wake it with the next visit. Not for an app that works when nobody enters. " +
				"Its status is then asleep, which is not a problem.",
			fields: ofApp(map[string]any{"minutes": number("Minutes without visits before it stops; 0 is always on", 0, db.MaxIdleSeconds/60)}), needs: []string{"app", "minutes"}, changes: true,
			run: assistantCall.idle,
		},
	}
	maps.Copy(assistantTools, sandboxTools())
}

func (call assistantCall) mayChange() bool { return requireMutator(call.identity) == nil }

// tools lists only what this assistant can use.
func (call assistantCall) tools() []map[string]any {
	list := []map[string]any{}
	for name, tool := range assistantTools {
		if tool.changes && !call.mayChange() {
			continue
		}
		schema := map[string]any{"type": "object", "properties": tool.fields, "additionalProperties": false}
		if tool.fields == nil {
			schema["properties"] = map[string]any{}
		}
		if tool.needs != nil {
			schema["required"] = tool.needs
		}
		list = append(list, map[string]any{
			"name": name, "description": tool.about, "inputSchema": schema,
			"annotations": map[string]any{"readOnlyHint": !tool.changes, "destructiveHint": tool.changes, "openWorldHint": false},
		})
	}
	slices.SortFunc(list, func(a, b map[string]any) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
	return list
}

// withImages is an answer that also has something to look at.
type withImages struct {
	answer any
	images []assistantImage
}

type assistantImage struct{ kind, data string }

func (call assistantCall) run(tool assistantTool, name string, raw json.RawMessage) (text string, images []assistantImage, err error) {
	if tool.changes && !call.mayChange() {
		return "", nil, errors.New("this assistant can only look: nothing has changed")
	}
	var args assistantArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", nil, fmt.Errorf("the arguments are not valid: %w", err)
		}
	}
	answer, err := tool.run(call, args)
	if tool.changes {
		// The API records what changed. This records that an assistant asked for it, also if it failed.
		about := map[string]string{"assistant": call.name, "app": args.App + args.Name + args.Sandbox, "ok": fmt.Sprint(err == nil)}
		actor := db.AuditActor{UserID: call.identity.UserID, Email: call.identity.Email}
		if failed := db.RecordAudit(call.ctx, call.appPool, call.identity.OrganizationID, "assistant."+strings.TrimPrefix(name, "norix_"), "assistant", call.name, actor, about); failed != nil {
			slog.Error("record the change of an assistant", "error", failed)
		}
	}
	if err != nil {
		return "", nil, err
	}
	if with, ok := answer.(withImages); ok {
		answer, images = with.answer, with.images
	}
	encoded, err := json.Marshal(answer)
	return string(encoded), images, err
}

func (call assistantCall) resources() ([]db.AssistantResource, error) {
	found, err := db.ListAssistantResources(call.ctx, call.appPool, call.identity.OrganizationID)
	if err != nil {
		slog.Error("list for an assistant", "error", err)
		return nil, errors.New("Norix could not read the apps, try again")
	}
	return found, nil
}

func (call assistantCall) list(args assistantArgs) (any, error) {
	found, err := call.resources()
	if err != nil {
		return nil, err
	}
	return map[string]any{"resources": slices.DeleteFunc(found, func(item db.AssistantResource) bool { return !args.in(item) })}, nil
}

func (args assistantArgs) in(item db.AssistantResource) bool {
	return (args.Project == "" || strings.EqualFold(args.Project, item.Project)) &&
		(args.Environment == "" || strings.EqualFold(args.Environment, item.Environment))
}

// find never chooses between two with the same name.
func (call assistantCall) find(args assistantArgs) (db.AssistantResource, error) {
	all, err := call.resources()
	if err != nil {
		return db.AssistantResource{}, err
	}
	var found []db.AssistantResource
	for _, item := range all {
		if item.ID == args.App || strings.EqualFold(item.Name, args.App) && args.in(item) {
			found = append(found, item)
		}
	}
	if len(found) == 1 {
		return found[0], nil
	}
	if len(found) == 0 {
		return db.AssistantResource{}, fmt.Errorf("there is nothing called %q: use norix_list to see the names", args.App)
	}
	places := make([]string, len(found))
	for i, item := range found {
		places[i] = fmt.Sprintf("%s in project %s, environment %s, id %s", item.Kind, item.Project, item.Environment, item.ID)
	}
	return db.AssistantResource{}, fmt.Errorf("%q is in several places, ask the person which one: %s", args.App, strings.Join(places, "; "))
}

func (call assistantCall) app(args assistantArgs) (db.AssistantResource, error) {
	item, err := call.find(args)
	if err == nil && item.Kind != "app" {
		err = fmt.Errorf("%s is a %s, and this works only with apps", item.Name, item.Kind)
	}
	return item, err
}

// workload is the app as the API gives it, to change one field and send it back.
func (call assistantCall) workload(args assistantArgs) (map[string]any, error) {
	item, err := call.app(args)
	if err != nil {
		return nil, err
	}
	var list struct{ Workloads []map[string]any }
	if err := call.rpc("WorkloadService/ListWorkloads", map[string]any{"projectId": item.ProjectID, "environmentId": item.EnvironmentID}, &list); err != nil {
		return nil, err
	}
	for _, workload := range list.Workloads {
		if workload["id"] == item.ID {
			return workload, nil
		}
	}
	return nil, fmt.Errorf("%s has just been deleted", item.Name)
}

func (call assistantCall) servers(assistantArgs) (any, error) {
	var list struct {
		Nodes []struct{ Name, Status string }
	}
	err := call.rpc("AgentService/ListNodes", map[string]any{}, &list)
	servers := []map[string]string{}
	for _, node := range list.Nodes {
		servers = append(servers, map[string]string{"name": node.Name, "status": node.Status})
	}
	return map[string]any{"servers": servers}, err
}

func (call assistantCall) logs(args assistantArgs) (any, error) {
	item, err := call.app(args)
	if err != nil {
		return nil, err
	}
	if args.Lines < 1 || args.Lines > 1000 {
		args.Lines = 100
	}
	var logs struct {
		Lines []string `json:"lines"`
	}
	err = call.rpc("WorkloadService/GetWorkloadLogs", map[string]any{"workloadId": item.ID, "tailLines": args.Lines}, &logs)
	return logs, err
}

func started(name any) map[string]any {
	return map[string]any{"app": name, "result": "started: use norix_status to see when it finishes"}
}

func (call assistantCall) deploy(args assistantArgs) (any, error) {
	workload, err := call.workload(args)
	if err != nil {
		return nil, err
	}
	if workload["sourceKind"] == "git" {
		if args.Image != "" {
			return nil, errors.New("this app comes from Git: an image cannot replace it")
		}
		return started(workload["name"]), call.rpc("WorkloadService/DeployFromGit", map[string]any{
			"workloadId": workload["id"], "gitUrl": workload["gitUrl"], "gitRef": workload["gitRef"],
			"dockerfilePath": workload["dockerfilePath"], "containerPort": workload["containerPort"],
		}, nil)
	}
	if args.Image != "" {
		workload["imageOrSource"] = args.Image
		if err := call.rpc("WorkloadService/UpdateWorkload", map[string]any{"workload": workload}, nil); err != nil {
			return nil, err
		}
	}
	return started(workload["name"]), call.start(workload)
}

func (call assistantCall) start(workload map[string]any) error {
	return call.rpc("WorkloadService/Deploy", map[string]any{
		"workload": map[string]any{"id": workload["id"]}, "containerPort": workload["containerPort"], "hostPort": workload["preferredHostPort"],
	}, nil)
}

type named struct{ ID, Name string }

func pick(what, wanted string, from []named) (string, error) {
	names := make([]string, len(from))
	for i, item := range from {
		if strings.EqualFold(item.Name, wanted) || wanted == "" && len(from) == 1 {
			return item.ID, nil
		}
		names[i] = item.Name
	}
	return "", fmt.Errorf("ask the person for the %s: %s", what, strings.Join(names, ", "))
}

func (call assistantCall) project(wanted string) (string, error) {
	var projects struct{ Projects []named }
	if err := call.rpc("ProjectService/ListProjects", map[string]any{}, &projects); err != nil {
		return "", err
	}
	return pick("project", wanted, projects.Projects)
}

func (call assistantCall) create(args assistantArgs) (any, error) {
	project, err := call.project(args.Project)
	if err != nil {
		return nil, err
	}
	environment := ""
	if args.Environment != "" {
		var list struct{ Environments []named }
		if err := call.rpc("ProjectService/ListEnvironments", map[string]any{"projectId": project}, &list); err != nil {
			return nil, err
		}
		if environment, err = pick("environment", args.Environment, list.Environments); err != nil {
			return nil, err
		}
	}
	if args.Port == 0 {
		args.Port = 80
	}
	var made struct{ Workload map[string]any }
	if err := call.rpc("WorkloadService/CreateWorkload", map[string]any{"workload": map[string]any{
		"projectId": project, "environmentId": environment, "name": args.Name, "sourceKind": "image", "imageOrSource": args.Image, "containerPort": args.Port,
	}}, &made); err != nil {
		return nil, err
	}
	return started(args.Name), call.start(made.Workload)
}

func (call assistantCall) rollback(args assistantArgs) (any, error) {
	item, err := call.app(args)
	if err != nil {
		return nil, err
	}
	var list struct{ Releases []struct{ ID string } }
	if err := call.rpc("WorkloadService/ListWorkloadReleases", map[string]any{"workloadId": item.ID, "limit": 2}, &list); err != nil {
		return nil, err
	}
	if len(list.Releases) < 2 {
		return nil, fmt.Errorf("%s has no previous version", item.Name)
	}
	return started(item.Name), call.rpc("WorkloadService/RollbackWorkload", map[string]any{"workloadId": item.ID, "releaseId": list.Releases[1].ID}, nil)
}

func (call assistantCall) idle(args assistantArgs) (any, error) {
	item, err := call.app(args)
	if err != nil {
		return nil, err
	}
	return map[string]any{"app": item.Name, "minutes": args.Minutes}, call.rpc("WorkloadService/SetWorkloadIdle", map[string]any{"workloadId": item.ID, "seconds": args.Minutes * 60}, nil)
}

func (call assistantCall) scale(args assistantArgs) (any, error) {
	if args.Replicas < 1 {
		return nil, errors.New("replicas must be 1 or more")
	}
	workload, err := call.workload(args)
	if err != nil {
		return nil, err
	}
	workload["replicaCount"] = args.Replicas
	return started(workload["name"]), call.rpc("WorkloadService/UpdateWorkload", map[string]any{"workload": workload}, nil)
}
