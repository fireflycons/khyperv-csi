package filecopy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus/hooks/test"
)

const waitFor = 5 * time.Second

func newTestManager() *Manager {
	log, _ := test.NewNullLogger()
	return NewManager(1, log)
}

// blockingReader returns data once released, and reports when it is first read.
type blockingReader struct {
	started chan struct{}
	release chan struct{}
	once    atomic.Bool
	data    io.Reader
}

func newBlockingReader(data []byte) *blockingReader {
	return &blockingReader{
		started: make(chan struct{}),
		release: make(chan struct{}),
		data:    bytes.NewReader(data),
	}
}

func (b *blockingReader) Read(p []byte) (int, error) {
	if b.once.CompareAndSwap(false, true) {
		close(b.started)
	}
	<-b.release
	return b.data.Read(p)
}

func (*blockingReader) Close() error { return nil }

func (b *blockingReader) open() (io.ReadCloser, error) { return b, nil }

func toFinal(final string) func(context.Context, string) (string, error) {
	return func(context.Context, string) (string, error) { return final, nil }
}

func (s *FileCopyTestSuite) waitForState(m *Manager, id string, want State) Status {
	var st Status
	s.Require().Eventually(func() bool {
		var ok bool
		st, ok = m.Status(id)
		return ok && st.State == want
	}, waitFor, 10*time.Millisecond)
	return st
}

func (s *FileCopyTestSuite) TestCopyMovesTempToFinal() {

	dir := s.T().TempDir()
	src := filepath.Join(dir, "src.vhdx")
	tmp := filepath.Join(dir, ".copying", "x.vhdx")
	final := filepath.Join(dir, "final.vhdx")
	data := bytes.Repeat([]byte("hyperv"), 500_000)
	s.Require().NoError(os.WriteFile(src, data, 0o600))

	var cleaned atomic.Bool
	var afterSaw []byte

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID:   "j1",
		Open: FromFile(src),
		Tmp:  tmp,
		After: func(_ context.Context, path string) (string, error) {
			var err error
			afterSaw, err = os.ReadFile(path)
			return final, err
		},
		Cleanup: func() { cleaned.Store(true) },
	}))

	st := s.waitForState(m, "j1", Done)

	s.Equal(final, st.Final)
	s.Equal(int64(len(data)), st.Copied)
	s.Equal(data, afterSaw, "After sees the complete copy")
	got, err := os.ReadFile(final)
	s.Require().NoError(err)
	s.Equal(data, got)
	s.NoFileExists(tmp)
	s.Eventually(cleaned.Load, waitFor, 10*time.Millisecond)
}

func (s *FileCopyTestSuite) TestFailedOpenLeavesNothing() {

	dir := s.T().TempDir()
	tmp := filepath.Join(dir, "x.vhdx")
	var cleaned atomic.Bool

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID:      "j1",
		Open:    FromFile(filepath.Join(dir, "missing")),
		Tmp:     tmp,
		After:   toFinal(filepath.Join(dir, "final.vhdx")),
		Cleanup: func() { cleaned.Store(true) },
	}))

	st := s.waitForState(m, "j1", Failed)

	s.Require().ErrorIs(st.Err, os.ErrNotExist)
	s.NoFileExists(tmp)
	s.Eventually(cleaned.Load, waitFor, 10*time.Millisecond)
}

func (s *FileCopyTestSuite) TestFailedAfterLeavesNothing() {

	dir := s.T().TempDir()
	tmp := filepath.Join(dir, "x.vhdx")
	final := filepath.Join(dir, "final.vhdx")
	afterErr := errors.New("reset failed")

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID:    "j1",
		Open:  newBlockingReaderReleased([]byte("data")).open,
		Tmp:   tmp,
		After: func(context.Context, string) (string, error) { return final, afterErr },
	}))

	st := s.waitForState(m, "j1", Failed)

	s.Require().ErrorIs(st.Err, afterErr)
	s.NoFileExists(tmp)
	s.NoFileExists(final)
}

func (s *FileCopyTestSuite) TestCancelRemovesTemp() {

	dir := s.T().TempDir()
	tmp := filepath.Join(dir, "x.vhdx")
	src := newBlockingReader([]byte("data"))
	var cleaned atomic.Bool

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID:      "j1",
		Open:    src.open,
		Tmp:     tmp,
		After:   toFinal(filepath.Join(dir, "final.vhdx")),
		Cleanup: func() { cleaned.Store(true) },
	}))

	<-src.started
	s.FileExists(tmp)

	// The reader is blocked; release it once the cancel is in, so the copy
	// sees the canceled context on its next read.
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(src.release)
	}()

	m.Cancel("j1")

	s.NoFileExists(tmp)
	s.True(cleaned.Load())

	_, ok := m.Status("j1")
	s.False(ok, "Cancel forgets the job")
}

func (s *FileCopyTestSuite) TestOneCopyAtATime() {

	dir := s.T().TempDir()
	first := newBlockingReader([]byte("first"))
	second := newBlockingReader([]byte("second"))

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{ID: "j1", Open: first.open, Tmp: filepath.Join(dir, "1.tmp"), After: toFinal(filepath.Join(dir, "1.vhdx"))}))
	<-first.started

	s.Require().NoError(m.Start(Job{ID: "j2", Open: second.open, Tmp: filepath.Join(dir, "2.tmp"), After: toFinal(filepath.Join(dir, "2.vhdx"))}))

	select {
	case <-second.started:
		s.FailNow("second copy started while the first was running")
	case <-time.After(200 * time.Millisecond):
	}

	close(first.release)
	s.waitForState(m, "j1", Done)

	select {
	case <-second.started:
	case <-time.After(waitFor):
		s.FailNow("second copy didn't start after the first ended")
	}

	close(second.release)
	s.waitForState(m, "j2", Done)
}

func (s *FileCopyTestSuite) TestCloseWaitsForJobs() {

	dir := s.T().TempDir()
	tmp := filepath.Join(dir, "x.vhdx")
	src := newBlockingReader([]byte("data"))
	var cleaned atomic.Bool

	m := newTestManager()

	s.Require().NoError(m.Start(Job{
		ID:      "j1",
		Open:    src.open,
		Tmp:     tmp,
		After:   toFinal(filepath.Join(dir, "final.vhdx")),
		Cleanup: func() { cleaned.Store(true) },
	}))

	<-src.started
	close(src.release)
	m.Close()

	s.True(cleaned.Load(), "Close returns after the job has ended")
	s.ErrorIs(m.Start(Job{ID: "j2"}), ErrClosed)
}

func (s *FileCopyTestSuite) TestStartRejectsKnownIDUntilForgotten() {

	dir := s.T().TempDir()
	job := Job{
		ID:    "j1",
		Open:  newBlockingReaderReleased([]byte("data")).open,
		Tmp:   filepath.Join(dir, "x.vhdx"),
		After: toFinal(filepath.Join(dir, "final.vhdx")),
	}

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(job))
	s.Require().ErrorIs(m.Start(job), ErrExists)

	s.waitForState(m, "j1", Done)
	m.Forget("j1")

	job.Open = newBlockingReaderReleased([]byte("again")).open
	s.Require().NoError(m.Start(job))
	s.waitForState(m, "j1", Done)
}

func newBlockingReaderReleased(data []byte) *blockingReader {
	b := newBlockingReader(data)
	close(b.release)
	return b
}

func (s *FileCopyTestSuite) TestWriteMakesTheFile() {

	dir := s.T().TempDir()
	tmp := filepath.Join(dir, ".copying", "x.vhdx")
	final := filepath.Join(dir, "final.vhdx")

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID:    "w",
		Write: func(_ context.Context, path string) error { return os.WriteFile(path, []byte("fixed"), 0o600) },
		Tmp:   tmp,
		After: toFinal(final),
	}))

	st := s.waitForState(m, "w", Done)
	s.Require().Equal(final, st.Final)

	data, err := os.ReadFile(final)
	s.Require().NoError(err)
	s.Require().Equal("fixed", string(data))
	s.Require().NoFileExists(tmp)
}

func (s *FileCopyTestSuite) TestFailedWriteRemovesTheFile() {

	dir := s.T().TempDir()
	tmp := filepath.Join(dir, "x.vhdx")
	failure := errors.New("New-VHD failed")

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID: "w",
		Write: func(_ context.Context, path string) error {
			s.Require().NoError(os.WriteFile(path, []byte("partial"), 0o600))
			return failure
		},
		Tmp:   tmp,
		After: toFinal(filepath.Join(dir, "final.vhdx")),
	}))

	st := s.waitForState(m, "w", Failed)
	s.Require().ErrorIs(st.Err, failure)
	s.Require().NoFileExists(tmp)
}

func (s *FileCopyTestSuite) TestCancelStopsWrite() {

	dir := s.T().TempDir()
	started := make(chan struct{})

	m := newTestManager()
	defer m.Close()

	s.Require().NoError(m.Start(Job{
		ID: "w",
		Write: func(ctx context.Context, _ string) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
		Tmp:   filepath.Join(dir, "x.vhdx"),
		After: toFinal(filepath.Join(dir, "final.vhdx")),
	}))

	<-started
	m.Cancel("w")

	_, known := m.Status("w")
	s.Require().False(known)
	s.Require().NoFileExists(filepath.Join(dir, "final.vhdx"))
}

func (s *FileCopyTestSuite) TestStartNeedsOneSource() {

	m := newTestManager()
	defer m.Close()

	write := func(context.Context, string) error { return nil }

	s.Require().ErrorIs(m.Start(Job{ID: "none", Tmp: "x", After: toFinal("y")}), ErrNoSource)
	s.Require().ErrorIs(m.Start(Job{ID: "both", Open: FromFile("a"), Write: write, Tmp: "x", After: toFinal("y")}), ErrNoSource)
}
