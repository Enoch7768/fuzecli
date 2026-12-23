package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type AgentRunStatus string

const (
	AgentRunRunning AgentRunStatus = "running"
	AgentRunSucceeded AgentRunStatus = "succeeded"
	AgentRunFailed AgentRunStatus = "failed"
	AgentRunAwaitingApproval AgentRunStatus = "awaiting_approval"
	AgentRunInterrupted AgentRunStatus = "interrupted"
	AgentRunCancelled AgentRunStatus = "cancelled"
)

type AgentRun struct {
	ID string `json:"id"`
	Status AgentRunStatus `json:"status"`
	Provider string `json:"provider,omitempty"`
	Model string `json:"model,omitempty"`
	Phase string `json:"phase,omitempty"`
	Progress []string `json:"progress,omitempty"`
	Steps int `json:"steps"`
	ToolCalls int `json:"tool_calls"`
	ChangedFiles []string `json:"changed_files,omitempty"`
	StartedAt time.Time `json:"started_at"`
	UpdatedAt time.Time `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// Prompts, model messages, tool arguments, and tool results are deliberately
	// excluded: they can contain credentials, private source, or other secrets.
}

type AgentRunStore struct {
	mu sync.RWMutex
	path string
	runs map[string]*AgentRun
	initErr error
}

func NewAgentRunStore(root string) *AgentRunStore {
	s := &AgentRunStore{runs: map[string]*AgentRun{}}
	if strings.TrimSpace(root) == "" { s.initErr = errors.New("agent run storage root is required"); return s }
	abs, err := filepath.Abs(root); if err != nil { s.initErr=err; return s }
	real, err := filepath.EvalSymlinks(abs); if err != nil { s.initErr=err; return s }
	dir := filepath.Join(real, ".aicli")
	if err=os.MkdirAll(dir,0700); err!=nil { s.initErr=err; return s }
	info,err:=os.Lstat(dir)
	if err!=nil || info.Mode()&os.ModeSymlink!=0 || !info.IsDir() { if err==nil {err=errors.New("agent run directory is not a real directory")}; s.initErr=err; return s }
	if err=os.Chmod(dir,0700); err!=nil {s.initErr=err;return s}
	s.path=filepath.Join(dir,"agent-runs.json")
	if err=s.load(); err!=nil {s.initErr=err}
	return s
}

func (s *AgentRunStore) load() error {
	info,err:=os.Lstat(s.path)
	if os.IsNotExist(err) {return nil}
	if err!=nil{return err}
	if info.Mode()&os.ModeSymlink!=0 || !info.Mode().IsRegular(){return errors.New("agent run state must be a regular non-symlink file")}
	if info.Size()>10<<20{return errors.New("agent run state exceeds 10 MiB")}
	if err=os.Chmod(s.path,0600);err!=nil{return err}
	data,err:=os.ReadFile(s.path);if err!=nil{return err}
	var runs []AgentRun
	if err=json.Unmarshal(data,&runs);err!=nil{return fmt.Errorf("decode agent run state: %w",err)}
	for i:=range runs {
		run:=runs[i]
		if run.ID=="" {continue}
		if run.Status==AgentRunRunning {
			run.Status=AgentRunInterrupted
			run.Phase="recovery"
			run.Progress=appendBounded(run.Progress,"Process restarted during execution; this run was not replayed. Review workspace changes before starting a new run.")
			now:=time.Now().UTC();run.UpdatedAt=now;run.FinishedAt=&now
		}
		copy:=run;s.runs[run.ID]=&copy
	}
	return s.persistLocked()
}

func (s *AgentRunStore) persistLocked() error {
	if s.path=="" {return errors.New("agent run persistence is unavailable")}
	values:=make([]AgentRun,0,len(s.runs))
	for _,run:=range s.runs { values=append(values,cloneAgentRun(run)) }
	sort.Slice(values,func(i,j int)bool{return values[i].StartedAt.After(values[j].StartedAt)})
	if len(values)>200 {values=values[:200]}
	data,err:=json.MarshalIndent(values,"","  ");if err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(s.path),".agent-runs-*.tmp");if err!=nil{return err}
	tmp:=f.Name();ok:=false
	defer func(){if !ok{_ = f.Close();_ = os.Remove(tmp)}}()
	if err=f.Chmod(0600);err!=nil{return err}
	if _,err=f.Write(data);err!=nil{return err}
	if err=f.Sync();err!=nil{return err}
	if err=f.Close();err!=nil{return err}
	if err=os.Rename(tmp,s.path);err!=nil{return err}
	ok=true
	return nil
}

func (s *AgentRunStore) Start(provider, model string) (AgentRun,error) {
	if s==nil{return AgentRun{},errors.New("agent run store is nil")}
	if s.initErr!=nil{return AgentRun{},fmt.Errorf("agent run persistence unavailable: %w",s.initErr)}
	now:=time.Now().UTC()
	run:=&AgentRun{ID:uuid.NewString(),Status:AgentRunRunning,Provider:provider,Model:model,Phase:"preparing",StartedAt:now,UpdatedAt:now}
	s.mu.Lock();defer s.mu.Unlock()
	s.runs[run.ID]=run
	if err:=s.persistLocked();err!=nil{delete(s.runs,run.ID);return AgentRun{},err}
	return cloneAgentRun(run),nil
}

func (s *AgentRunStore) Progress(id, phase, message string, steps, calls int) error {
	if s==nil{return errors.New("agent run store is nil")}
	s.mu.Lock();defer s.mu.Unlock()
	run:=s.runs[id];if run==nil{return errors.New("agent run not found")}
	if run.Status!=AgentRunRunning{return errors.New("agent run is no longer active")}
	run.Phase=phase;run.Progress=appendBounded(run.Progress,message);if steps>run.Steps{run.Steps=steps};if calls>run.ToolCalls{run.ToolCalls=calls};run.UpdatedAt=time.Now().UTC()
	return s.persistLocked()
}

func (s *AgentRunStore) Finish(id string,status AgentRunStatus,steps,calls int,files []string) error {
	if s==nil{return errors.New("agent run store is nil")}
	if status!=AgentRunSucceeded && status!=AgentRunFailed && status!=AgentRunAwaitingApproval && status!=AgentRunCancelled{return errors.New("invalid terminal agent run status")}
	s.mu.Lock();defer s.mu.Unlock()
	run:=s.runs[id];if run==nil{return errors.New("agent run not found")}
	if run.Status!=AgentRunRunning{return errors.New("agent run is no longer active")}
	run.Status=status;run.Steps=steps;run.ToolCalls=calls;run.ChangedFiles=append([]string(nil),files...);run.UpdatedAt=time.Now().UTC();now:=run.UpdatedAt;run.FinishedAt=&now
	if status==AgentRunSucceeded{run.Phase="complete"}else if status==AgentRunAwaitingApproval{run.Phase="approval"}else if status==AgentRunCancelled{run.Phase="cancelled"}else{run.Phase="failed"}
	return s.persistLocked()
}

func (s *AgentRunStore) Get(id string)(AgentRun,bool){
	if s==nil{return AgentRun{},false};s.mu.RLock();defer s.mu.RUnlock();run,ok:=s.runs[id];if !ok{return AgentRun{},false};return cloneAgentRun(run),true
}
func (s *AgentRunStore) List()[]AgentRun{
	if s==nil{return nil};s.mu.RLock();defer s.mu.RUnlock();out:=make([]AgentRun,0,len(s.runs));for _,run:=range s.runs{out=append(out,cloneAgentRun(run))};sort.Slice(out,func(i,j int)bool{return out[i].StartedAt.After(out[j].StartedAt)});return out
}
func appendBounded(values []string,value string)[]string{if strings.TrimSpace(value)==""{return values};values=append(values,value);if len(values)>256{return append([]string(nil),values[len(values)-256:]...)};return values}
func cloneAgentRun(run *AgentRun)AgentRun{out:=*run;out.Progress=append([]string(nil),run.Progress...);out.ChangedFiles=append([]string(nil),run.ChangedFiles...);if run.FinishedAt!=nil{v:=*run.FinishedAt;out.FinishedAt=&v};return out}
