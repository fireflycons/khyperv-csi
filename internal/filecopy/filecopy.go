// Package filecopy copies files in background jobs, so that long copies
// never hold up the caller. The service uses it to copy VHDX files for
// snapshots, restores and clones, and to create fixed VHDX files, which takes
// as long as a copy.
package filecopy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/sirupsen/logrus"
)

const (
	bufferSize = 1 << 20

	// dirMode is the mode of directories made for copies.
	dirMode os.FileMode = 0o755
)

// State is where a job has got to.
type State int

const (
	// Running jobs are waiting for their turn or copying.
	Running State = iota
	// Done jobs have renamed the copy to its final path.
	Done
	// Failed jobs have removed their partial copy.
	Failed
)

func (s State) String() string {
	switch s {
	case Running:
		return "running"
	case Done:
		return "done"
	case Failed:
		return "failed"
	default:
		return fmt.Sprintf("State(%d)", int(s))
	}
}

// ErrExists is returned by Start when a job with the same ID is known.
var ErrExists = errors.New("job already exists")

// ErrClosed is returned by Start after Close.
var ErrClosed = errors.New("copy manager is closed")

// ErrNoSource is returned by Start when a job has neither Open nor Write, or both.
var ErrNoSource = errors.New("job needs either Open or Write")

// Job describes one copy.
type Job struct {
	// ID identifies the job to Status, Cancel and Forget.
	ID string

	// Open opens the source. It is called when the job's turn comes.
	Open func() (io.ReadCloser, error)

	// Write, instead of Open, makes the file at Tmp itself when the job's
	// turn comes. It must return soon after ctx ends.
	Write func(ctx context.Context, tmp string) error

	// Tmp is the path the copy is written to. Its directory is created if
	// needed, and the file is removed if the job fails or is canceled.
	Tmp string

	// After runs once the copy is complete and closed. It returns the final
	// path, which Tmp is then renamed to.
	After func(ctx context.Context, tmp string) (string, error)

	// Cleanup, if set, runs when the job ends, whatever the result.
	Cleanup func()
}

// Status reports a job's progress.
type Status struct {
	State  State
	Copied int64
	Final  string
	Err    error
}

type job struct {
	Job
	cancel context.CancelFunc
	done   chan struct{}
	status Status
}

// Manager runs copy jobs, a limited number at a time.
type Manager struct {
	mu     sync.Mutex
	jobs   map[string]*job
	slots  chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	log    logrus.FieldLogger
}

// NewManager returns a manager that runs at most maxConcurrent copies at once.
func NewManager(maxConcurrent int, log logrus.FieldLogger) *Manager {

	ctx, cancel := context.WithCancel(context.Background())

	return &Manager{
		jobs:   map[string]*job{},
		slots:  make(chan struct{}, maxConcurrent),
		ctx:    ctx,
		cancel: cancel,
		log:    log,
	}
}

// Start starts a job and returns at once.
func (m *Manager) Start(j Job) error {

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.ctx.Err() != nil {
		return ErrClosed
	}

	if (j.Open == nil) == (j.Write == nil) {
		return fmt.Errorf("%w: %s", ErrNoSource, j.ID)
	}

	if _, ok := m.jobs[j.ID]; ok {
		return fmt.Errorf("%w: %s", ErrExists, j.ID)
	}

	ctx, cancel := context.WithCancel(m.ctx)
	r := &job{
		Job:    j,
		cancel: cancel,
		done:   make(chan struct{}),
	}

	m.jobs[j.ID] = r
	m.wg.Add(1)

	go m.run(ctx, r)

	return nil
}

// Status returns the job's status, and false if the job isn't known.
func (m *Manager) Status(id string) (Status, bool) {

	m.mu.Lock()
	defer m.mu.Unlock()

	r, ok := m.jobs[id]

	if !ok {
		return Status{}, false
	}

	return r.status, true
}

// Cancel stops the job if it is running, waits for it to end, and forgets
// it. It does nothing if the job isn't known.
func (m *Manager) Cancel(id string) {

	m.mu.Lock()
	r, ok := m.jobs[id]
	m.mu.Unlock()

	if !ok {
		return
	}

	r.cancel()
	<-r.done
	m.Forget(id)
}

// Forget removes an ended job's record, so that the ID can be started again.
// It does nothing to a running job.
func (m *Manager) Forget(id string) {

	m.mu.Lock()
	defer m.mu.Unlock()

	if r, ok := m.jobs[id]; ok && r.status.State != Running {
		delete(m.jobs, id)
	}
}

// Close cancels every job and waits for them to end.
func (m *Manager) Close() {

	m.mu.Lock()
	m.cancel()
	m.mu.Unlock()

	m.wg.Wait()
}

func (m *Manager) run(ctx context.Context, r *job) {

	defer m.wg.Done()
	defer close(r.done)
	defer r.cancel()

	if r.Cleanup != nil {
		defer r.Cleanup()
	}

	log := m.log.WithField("job", r.ID)

	final, err := m.copy(ctx, r)

	m.mu.Lock()
	defer m.mu.Unlock()

	if err != nil {
		_ = os.Remove(r.Tmp)
		r.status.State = Failed
		r.status.Err = err
		log.WithError(err).Error("Copy failed")
		return
	}

	r.status.State = Done
	r.status.Final = final
	log.WithFields(logrus.Fields{"bytes": r.status.Copied, "path": final}).Info("Copy done")
}

func (m *Manager) copy(ctx context.Context, r *job) (string, error) {

	// Wait for a slot
	select {
	case m.slots <- struct{}{}:
		defer func() { <-m.slots }()
	case <-ctx.Done():
		return "", ctx.Err()
	}

	m.log.WithField("job", r.ID).Debug("Copy started")

	if err := m.writeFile(ctx, r); err != nil {
		return "", err
	}

	final, err := r.After(ctx, r.Tmp)

	if err != nil {
		return "", err
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}

	if err := os.Rename(r.Tmp, final); err != nil {
		return "", err
	}

	return final, nil
}

func (m *Manager) writeFile(ctx context.Context, r *job) error {

	if err := os.MkdirAll(filepath.Dir(r.Tmp), dirMode); err != nil {
		return err
	}

	if r.Write != nil {
		if err := r.Write(ctx, r.Tmp); err != nil {
			return err
		}

		return ctx.Err()
	}

	src, err := r.Open()

	if err != nil {
		return err
	}

	defer src.Close()

	dst, err := os.Create(r.Tmp)

	if err != nil {
		return err
	}

	_, err = io.CopyBuffer(dst, &progressReader{ctx: ctx, r: src, m: m, job: r}, make([]byte, bufferSize))

	if err == nil {
		err = dst.Sync()
	}

	if cerr := dst.Close(); err == nil {
		err = cerr
	}

	return err
}

// progressReader stops the copy when its context ends, and counts the bytes.
type progressReader struct {
	ctx context.Context
	r   io.Reader
	m   *Manager
	job *job
}

func (p *progressReader) Read(b []byte) (int, error) {

	if err := p.ctx.Err(); err != nil {
		return 0, err
	}

	n, err := p.r.Read(b)

	p.m.mu.Lock()
	p.job.status.Copied += int64(n)
	p.m.mu.Unlock()

	return n, err
}

// FromFile returns an Open function for a file.
func FromFile(path string) func() (io.ReadCloser, error) {
	return func() (io.ReadCloser, error) {
		return os.Open(path)
	}
}
