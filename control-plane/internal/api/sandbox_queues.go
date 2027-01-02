package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// The queues whose messages start a sandbox (#495). Another kind of queue is another sandboxQueue.

// queueMessage is one that somebody has to answer, or it comes back. Its id is the same when it does.
type queueMessage struct {
	id   string
	data []byte
	done func(context.Context) error
	// back leaves it for later, and drop forever.
	back func(time.Duration) error
	drop func(why string) error
}

type sandboxQueue interface {
	// next waits for some messages. None, and no error: there is nothing now.
	next(ctx context.Context) ([]queueMessage, error)
	close()
}

const (
	queueLook  = 10 * time.Second // For new triggers, and after a problem.
	queueWait  = 20 * time.Second
	queueAtMax = 10
)

func queuePolicy() gitssrf.Policy { return gitssrf.PolicyFromEnv().WithPrivateNetworks() }

func checkQueueAddress(address string) error {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "nats" && parsed.Scheme != "tls" || parsed.Hostname() == "" || parsed.User != nil || strings.Trim(parsed.Path, "/") != "" {
		return db.SandboxProblemf(db.SandboxInvalid, "the address of the queue is like nats://queue.example.com:4222, or tls://, without a password")
	}
	return nil
}

// readQueues keeps a reader for each trigger of a queue: only in the panel that leads.
func readQueues(ctx context.Context, appPool, systemPool *pgxpool.Pool) {
	readers := map[db.QueueTrigger]context.CancelFunc{}
	tick := time.NewTicker(queueLook)
	defer tick.Stop()
	for {
		all, err := db.QueueTriggers(ctx, systemPool)
		if err != nil && ctx.Err() == nil {
			slog.Error("queues of the triggers", "error", err)
		}
		if err == nil {
			wanted := map[db.QueueTrigger]bool{}
			for _, trigger := range all {
				wanted[trigger] = true
				if readers[trigger] == nil {
					reading, stop := context.WithCancel(ctx)
					readers[trigger] = stop
					go readQueue(reading, appPool, trigger)
				}
			}
			for trigger, stop := range readers {
				if !wanted[trigger] {
					stop()
					delete(readers, trigger)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func readQueue(ctx context.Context, pool *pgxpool.Pool, trigger db.QueueTrigger) {
	say := func(problem string) {
		if err := db.SetTriggerError(ctx, pool, trigger.OrganizationID, trigger.ID, problem); err != nil && ctx.Err() == nil {
			slog.Error("save the state of a queue", "error", err)
		}
	}
	for ctx.Err() == nil {
		err := func() error {
			queue, err := openNats(ctx, trigger)
			if err != nil {
				return err
			}
			defer queue.close()
			say("")
			for {
				messages, err := queue.next(ctx)
				if err != nil {
					return err
				}
				for _, message := range messages {
					if err := takeMessage(ctx, pool, trigger, message, say); err != nil {
						return err
					}
				}
			}
		}()
		if ctx.Err() != nil {
			return
		}
		say("the queue: " + err.Error())
		select {
		case <-ctx.Done():
		case <-time.After(queueLook):
		}
	}
}

// takeMessage answers the queue only when the delivery is saved. If the panel stops before, the message comes back with
// the same id, and it is still one run.
func takeMessage(ctx context.Context, pool *pgxpool.Pool, trigger db.QueueTrigger, message queueMessage, say func(string)) error {
	_, _, err := db.Deliver(ctx, pool, trigger.OrganizationID, trigger.ID, db.Delivery{ID: message.id, Input: message.data})
	var problem *db.SandboxProblem
	switch {
	case err == nil:
		wakeSandboxRuns()
		return message.done(ctx)
	case errors.Is(err, db.ErrTriggerFull), errors.Is(err, db.ErrTriggerPaused):
		return message.back(30 * time.Second)
	case errors.As(err, &problem): // It would be wrong each time.
		say("a message was left out: " + problem.Message)
		return message.drop(problem.Message)
	}
	return err
}

type natsQueue struct {
	connection *nats.Conn
	consumer   jetstream.Consumer
	stream     string
}

type natsDialer struct{ ctx context.Context }

// Dial checks each address when it opens it, also the ones that the server says about its neighbours.
func (d natsDialer) Dial(network, address string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(d.ctx, 10*time.Second)
	defer cancel()
	return queuePolicy().Dial(ctx, network, address)
}

func openNats(ctx context.Context, trigger db.QueueTrigger) (sandboxQueue, error) {
	options := []nats.Option{nats.Name("norix"), nats.SetCustomDialer(natsDialer{ctx}), nats.SkipHostLookup(), nats.NoReconnect(), nats.Timeout(10 * time.Second)}
	switch user, password, pair := strings.Cut(trigger.Key, ":"); {
	case trigger.Key == "":
	case strings.Contains(trigger.Key, "BEGIN NATS USER JWT"):
		options = append(options, nats.UserCredentialBytes([]byte(trigger.Key)))
	case pair:
		options = append(options, nats.UserInfo(user, password))
	default:
		options = append(options, nats.Token(trigger.Key))
	}
	connection, err := nats.Connect(trigger.Address, options...)
	if err != nil {
		return nil, fmt.Errorf("it does not answer, or does not let Norix in: %w", err)
	}
	queue, err := natsConsumer(ctx, connection, trigger)
	if err != nil {
		connection.Close()
		return nil, err
	}
	return queue, nil
}

func natsConsumer(ctx context.Context, connection *nats.Conn, trigger db.QueueTrigger) (*natsQueue, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	js, err := jetstream.New(connection)
	if err != nil {
		return nil, err
	}
	stream, err := js.Stream(ctx, trigger.Stream)
	if err != nil {
		return nil, fmt.Errorf("the stream %s: %w", trigger.Stream, err)
	}
	from := trigger.CreatedAt
	config := jetstream.ConsumerConfig{
		Durable: "norix-" + trigger.ID, Description: "Norix reads it to start sandboxes", FilterSubject: trigger.Subject, AckPolicy: jetstream.AckExplicitPolicy, AckWait: time.Minute,
		MaxAckPending: 2 * queueAtMax, InactiveThreshold: 30 * 24 * time.Hour, DeliverPolicy: jetstream.DeliverByStartTimePolicy, OptStartTime: &from,
	}
	if stream.CachedInfo().Config.Retention == jetstream.WorkQueuePolicy { // It does not permit to start in the middle.
		config.DeliverPolicy, config.OptStartTime = jetstream.DeliverAllPolicy, nil
	}
	consumer, err := stream.CreateOrUpdateConsumer(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("the stream %s does not let Norix read: %w", trigger.Stream, err)
	}
	return &natsQueue{connection, consumer, trigger.Stream}, nil
}

func (q *natsQueue) close() { q.connection.Close() }

func (q *natsQueue) next(ctx context.Context) (out []queueMessage, err error) {
	wait, cancel := context.WithTimeout(ctx, queueWait)
	defer cancel()
	batch, err := q.consumer.Fetch(queueAtMax, jetstream.FetchContext(wait))
	if err != nil {
		return nil, err
	}
	for message := range batch.Messages() {
		meta, err := message.Metadata()
		if err != nil {
			return nil, err
		}
		out = append(out, queueMessage{
			// A stream that was deleted and made again counts from 1.
			id: fmt.Sprintf("nats:%s:%d:%d", q.stream, meta.Sequence.Stream, meta.Timestamp.UnixNano()), data: message.Data(),
			done: message.DoubleAck, back: message.NakWithDelay, drop: message.TermWithReason,
		})
	}
	err = batch.Error()
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, nats.ErrTimeout) || errors.Is(err, jetstream.ErrNoMessages) {
		err = nil
	}
	if err == nil && !q.connection.IsConnected() {
		err = errors.New("the connection was cut")
	}
	return out, err
}
