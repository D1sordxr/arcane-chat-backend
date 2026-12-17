package stream_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	"github.com/D1sordxr/arcane-chat-backend/internal/infrastructure/redis/stream"
)

type fakeRedisServer struct {
	listener net.Listener
	mu       sync.Mutex
	commands [][]string
	conns    []net.Conn
	replyFn  func(cmd []string) string
	wg       sync.WaitGroup
}

func startFakeRedis(t *testing.T, replyFn func(cmd []string) string) *fakeRedisServer {
	t.Helper()

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	s := &fakeRedisServer{
		listener: ln,
		replyFn:  replyFn,
	}

	s.wg.Add(1)
	go s.acceptLoop()

	t.Cleanup(func() {
		_ = s.listener.Close()
		s.mu.Lock()
		for _, conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()
		s.wg.Wait()
	})

	return s
}

func (s *fakeRedisServer) addr() string {
	return s.listener.Addr().String()
}

func (s *fakeRedisServer) recordedCommands() [][]string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([][]string, len(s.commands))
	copy(out, s.commands)
	return out
}

func (s *fakeRedisServer) acceptLoop() {
	defer s.wg.Done()

	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()
		s.wg.Add(1)
		go s.serveConn(conn)
	}
}

func (s *fakeRedisServer) serveConn(conn net.Conn) {
	defer s.wg.Done()
	defer func() { _ = conn.Close() }()

	r := bufio.NewReader(conn)
	for {
		cmd, err := readRESPArray(r)
		if err != nil {
			return
		}

		var reply string
		switch strings.ToUpper(cmd[0]) {
		case "HELLO":
			reply = "*0\r\n"
		case "PING":
			reply = "+PONG\r\n"
		case "CLIENT":
			reply = "+OK\r\n"
		default:
			s.mu.Lock()
			s.commands = append(s.commands, cmd)
			s.mu.Unlock()
			reply = s.replyFn(cmd)
		}

		if _, err = conn.Write([]byte(reply)); err != nil {
			return
		}
	}
}

func readRESPArray(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return nil, fmt.Errorf("unexpected RESP prefix: %q", line)
	}
	count, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}

	args := make([]string, 0, count)
	for range count {
		sizeLine, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		sizeLine = strings.TrimSuffix(sizeLine, "\r\n")
		size, err := strconv.Atoi(strings.TrimPrefix(sizeLine, "$"))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err = io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}

	return args, nil
}

func newTestClient(t *testing.T, addr string) *redis.Client {
	t.Helper()

	client := redis.NewClient(&redis.Options{
		Addr:            addr,
		Protocol:        2,
		DisableIdentity: true,
		MaxRetries:      -1,
		DialTimeout:     time.Second,
		ReadTimeout:     time.Second,
	})
	t.Cleanup(func() {
		_ = client.Close()
	})

	return client
}

func TestOutboxPublisherEmptyBatch(t *testing.T) {
	t.Parallel()

	client := newTestClient(t, "127.0.0.1:1")
	pub := stream.NewOutboxPublisher(client, "chat:events", 5000)

	ids, err := pub.PublishBatch(context.Background(), nil)
	if err != nil {
		t.Fatalf("PublishBatch() err = %v, want nil", err)
	}
	if len(ids) != 0 {
		t.Errorf("PublishBatch() ids = %v, want empty", ids)
	}
}

func TestOutboxPublisherPublishesBatchWithPipelineAndMaxLen(t *testing.T) {
	t.Parallel()

	var seq atomic.Int64
	srv := startFakeRedis(t, func(_ []string) string {
		id := fmt.Sprintf("1700000000000-%d", seq.Add(1))
		return fmt.Sprintf("$%d\r\n%s\r\n", len(id), id)
	})

	client := newTestClient(t, srv.addr())
	pub := stream.NewOutboxPublisher(client, "chat:events", 5000)

	id1, id2 := uuid.New(), uuid.New()
	records := []domainOutbox.Outbox{
		{OutboxID: id1, EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":1}`)},
		{OutboxID: id2, EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":2}`)},
	}

	got, err := pub.PublishBatch(context.Background(), records)
	if err != nil {
		t.Fatalf("PublishBatch() err = %v, want nil", err)
	}
	if !slices.Equal(got, []uuid.UUID{id1, id2}) {
		t.Errorf("PublishBatch() ids = %v, want [%s %s]", got, id1, id2)
	}

	cmds := srv.recordedCommands()
	if len(cmds) != 2 {
		t.Fatalf("recorded commands = %d, want 2", len(cmds))
	}

	wantFirst := []string{
		"xadd", "chat:events", "maxlen", "~", "5000", "*",
		stream.FieldID, id1.String(),
		stream.FieldEntity, string(domainOutbox.EntityMessage),
		stream.FieldPayload, `{"id":1}`,
	}
	if !slices.Equal(cmds[0], wantFirst) {
		t.Errorf("cmd[0] = %v, want %v", cmds[0], wantFirst)
	}

	wantSecond := []string{
		"xadd", "chat:events", "maxlen", "~", "5000", "*",
		stream.FieldID, id2.String(),
		stream.FieldEntity, string(domainOutbox.EntityMessage),
		stream.FieldPayload, `{"id":2}`,
	}
	if !slices.Equal(cmds[1], wantSecond) {
		t.Errorf("cmd[1] = %v, want %v", cmds[1], wantSecond)
	}
}

func TestOutboxPublisherPartialFailure(t *testing.T) {
	t.Parallel()

	var seq atomic.Int64
	srv := startFakeRedis(t, func(_ []string) string {
		n := seq.Add(1)
		if n == 2 {
			return "-ERR OOM command not allowed\r\n"
		}
		id := fmt.Sprintf("1700000000000-%d", n)
		return fmt.Sprintf("$%d\r\n%s\r\n", len(id), id)
	})

	client := newTestClient(t, srv.addr())
	pub := stream.NewOutboxPublisher(client, "chat:events", 0)

	id1, id2, id3 := uuid.New(), uuid.New(), uuid.New()
	records := []domainOutbox.Outbox{
		{OutboxID: id1, EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":1}`)},
		{OutboxID: id2, EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":2}`)},
		{OutboxID: id3, EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":3}`)},
	}

	got, err := pub.PublishBatch(context.Background(), records)
	if err == nil {
		t.Fatal("PublishBatch() err = nil, want error")
	}
	if !slices.Equal(got, []uuid.UUID{id1, id3}) {
		t.Errorf("PublishBatch() ids = %v, want [%s %s]", got, id1, id3)
	}
}

func TestOutboxPublisherConnectionError(t *testing.T) {
	t.Parallel()

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	client := newTestClient(t, addr)
	pub := stream.NewOutboxPublisher(client, "chat:events", 1000)

	records := []domainOutbox.Outbox{
		{OutboxID: uuid.New(), EntityName: domainOutbox.EntityMessage, Payload: []byte(`{"id":1}`)},
	}

	got, err := pub.PublishBatch(context.Background(), records)
	if err == nil {
		t.Fatal("PublishBatch() err = nil, want error")
	}
	if len(got) != 0 {
		t.Errorf("PublishBatch() ids = %v, want empty", got)
	}
}
