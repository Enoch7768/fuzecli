package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type JobRunner struct {
	mu sync.RWMutex
	jobs map[string]*BackgroundJob
	cancels map[string]context.CancelFunc
	persistPath string
	initErr error
}

func NewJobRunner() *JobRunner {
	return &JobRunner{jobs: map[string]*BackgroundJob{}, cancels: map[string]context.CancelFunc{}}
}

// NewJobRunnerAt persists job state in the workspace's private .aicli directory.
// Work that was running during a process restart is marked failed rather than
// being reported as successful or silently replayed.
func NewJobRunnerAt(root string) *JobRunner {
	r := NewJobRunner()
	if strings.TrimSpace(root)=="" { r.initErr=errors.New("job storage root is required"); return r }
	abs,err:=filepath.Abs(root); if err!=nil { r.initErr=err; return r }
	real,err:=filepath.EvalSymlinks(abs); if err!=nil { r.initErr=err; return r }
	dir:=filepath.Join(real,".aicli")
	if err:=os.MkdirAll(dir,0700); err!=nil { r.initErr=fmt.Errorf("create job storage directory: %w",err); return r }
	if info,err:=os.Lstat(dir); err!=nil || info.Mode()&os.ModeSymlink!=0 || !info.IsDir() {
		if err==nil { err=errors.New("job storage directory is not a real directory") }
		r.initErr=err; return r
	}
	if err:=os.Chmod(dir,0700);err!=nil { r.initErr=fmt.Errorf("secure job storage directory: %w",err);return r }
	r.persistPath=filepath.Join(dir,"jobs.json")
	if err:=r.load(); err!=nil { r.initErr=err }
	return r
}

func (r *JobRunner) load() error {
	info,err:=os.Lstat(r.persistPath)
	if os.IsNotExist(err) { return nil }
	if err!=nil { return err }
	if info.Mode()&os.ModeSymlink!=0 || !info.Mode().IsRegular() { return errors.New("job state file must be a regular non-symlink file") }
	if err:=os.Chmod(r.persistPath,0600);err!=nil{return fmt.Errorf("secure job state file: %w",err)}
	if info.Size()>10<<20 { return errors.New("job state file exceeds 10 MiB") }
	data,err:=os.ReadFile(r.persistPath); if err!=nil{return err}
	var saved []BackgroundJob
	if err:=json.Unmarshal(data,&saved);err!=nil{return fmt.Errorf("decode persisted jobs: %w",err)}
	for i:=range saved {
		job:=saved[i]
		if job.ID=="" { continue }
		if job.Status==JobQueued || job.Status==JobRunning {
			job.Status=JobInterrupted
			job.Error="FUZECLI restarted before this job completed; it was not automatically replayed."
			now:=time.Now().UTC();job.FinishedAt=&now
		}
		copy:=job;r.jobs[job.ID]=&copy
	}
	return r.persistLocked()
}

func (r *JobRunner) persistLocked() error {
	if r.persistPath=="" { return nil }
	jobs:=make([]BackgroundJob,0,len(r.jobs))
	for _,job:=range r.jobs { jobs=append(jobs,cloneJob(job)) }
	data,err:=json.MarshalIndent(jobs,"","  ");if err!=nil{return err}
	file,err:=os.CreateTemp(filepath.Dir(r.persistPath),".jobs-*.tmp");if err!=nil{return err}
	tmp:=file.Name();ok:=false
	defer func(){if !ok{_ = file.Close();_ = os.Remove(tmp)}}()
	if err:=file.Chmod(0600);err!=nil{return err}
	if _,err:=file.Write(data);err!=nil{return err}
	if err:=file.Sync();err!=nil{return err}
	if err:=file.Close();err!=nil{return err}
	if err:=os.Rename(tmp,r.persistPath);err!=nil{return err}
	ok=true
	return nil
}

func (r *JobRunner) Start(ctx context.Context, prompt string, work func(context.Context, func(string)) (string, error)) (BackgroundJob, error) {
	if r == nil {
		return BackgroundJob{}, errors.New("job runner is nil")
	}
	if ctx == nil {
		return BackgroundJob{}, errors.New("job context is required")
	}
	if work == nil {
		return BackgroundJob{}, errors.New("job work is required")
	}
	if r.initErr != nil { return BackgroundJob{}, fmt.Errorf("job persistence unavailable: %w",r.initErr) }
	jobContext, cancel := context.WithCancel(ctx)
	job := &BackgroundJob{
		ID:        uuid.NewString(),
		Prompt:    prompt,
		Status:    JobQueued,
		StartedAt: time.Now().UTC(),
	}
	r.mu.Lock()
	r.jobs[job.ID] = job
	r.cancels[job.ID] = cancel
	if err:=r.persistLocked();err!=nil { delete(r.jobs,job.ID); delete(r.cancels,job.ID); r.mu.Unlock(); cancel(); return BackgroundJob{},fmt.Errorf("persist queued job: %w",err) }
	snapshot := cloneJob(job)
	r.mu.Unlock()

	go func() {
		r.mu.Lock()
		job.Status = JobRunning
		startPersistErr:=r.persistLocked()
		r.mu.Unlock()
		if startPersistErr!=nil {
			r.mu.Lock();now:=time.Now().UTC();job.Status=JobFailed;job.Error="could not persist running job state: "+startPersistErr.Error();job.FinishedAt=&now;delete(r.cancels,job.ID);_ = r.persistLocked();r.mu.Unlock();cancel();return
		}

		var progressPersistErr error
		result, err := work(jobContext, func(message string) {
			r.mu.Lock()
			job.Progress = append(job.Progress, message)
			if persistErr:=r.persistLocked();persistErr!=nil && progressPersistErr==nil { progressPersistErr=persistErr }
			r.mu.Unlock()
		})
		now := time.Now().UTC()

		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.cancels,job.ID)
		defer cancel()
		job.FinishedAt = &now
		if progressPersistErr!=nil { job.Status=JobFailed;job.Error="could not persist job progress: "+progressPersistErr.Error();_ = r.persistLocked();return }
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(jobContext.Err(), context.Canceled) || errors.Is(jobContext.Err(), context.DeadlineExceeded) {
				job.Status = JobCancelled
			} else {
				job.Status = JobFailed
				job.Error = err.Error()
			}
			_ = r.persistLocked()
			return
		}
		if jobContext.Err() != nil {
			job.Status = JobCancelled
			_ = r.persistLocked()
			return
		}
		job.Status = JobSucceeded
		job.Result = result
		if persistErr:=r.persistLocked();persistErr!=nil { job.Status=JobFailed;job.Result="";job.Error="could not persist completed job state: "+persistErr.Error();_ = r.persistLocked() }
	}()

	return snapshot, nil
}


// Cancel requests cancellation of a running job. The worker owns the final
// status transition so a cancellation request is not mistaken for completion.
func (r *JobRunner) Cancel(id string) bool {
	if r == nil { return false }
	r.mu.Lock()
	defer r.mu.Unlock()
	cancel,ok:=r.cancels[id]
	if !ok { return false }
	cancel()
	job:=r.jobs[id]
	if job!=nil {
		job.Progress=append(job.Progress,"Cancellation requested")
		_ = r.persistLocked()
	}
	return true
}

func (r *JobRunner) Get(id string) (BackgroundJob, bool) {
	if r == nil {
		return BackgroundJob{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	job, ok := r.jobs[id]
	if !ok {
		return BackgroundJob{}, false
	}
	return cloneJob(job), true
}

func (r *JobRunner) List() []BackgroundJob {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]BackgroundJob, 0, len(r.jobs))
	for _, job := range r.jobs {
		out = append(out, cloneJob(job))
	}
	return out
}

func cloneJob(job *BackgroundJob) BackgroundJob {
	copy := *job
	copy.Progress = append([]string(nil), job.Progress...)
	if job.FinishedAt != nil {
		finished := *job.FinishedAt
		copy.FinishedAt = &finished
	}
	return copy
}
