package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/D2LE2/norix/control-plane/internal/db"
	"github.com/D2LE2/norix/control-plane/internal/gitssrf"
	"github.com/D2LE2/norix/control-plane/internal/natsstream"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The queues whose messages start a sandbox (#495). Another kind of queue is another sandboxQueue.

// queueMessage is one that somebody has to answer, or it comes back. Its id is the same when it does.
type queueMessage struct {
	id   string
	data []byte
	done func() error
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
		return message.done()
	case errors.Is(err, db.ErrTriggerFull), errors.Is(err, db.ErrTriggerPaused):
		return message.back(30 * time.Second)
	case errors.As(err, &problem): // It would be wrong each time.
		say("a message was left out: " + problem.Message)
		return message.drop(problem.Message)
	}
	return err
}

type natsQueue struct {
	connection *natsstream.Conn
	consumer   *natsstream.Consumer
	stream     string
}

func openNats(ctx context.Context, trigger db.QueueTrigger) (sandboxQueue, error) {
	// One more than what fits, to know that it does not.
	connection, err := natsstream.Connect(ctx, trigger.Address, natsstream.Options{Key: trigger.Key, Keep: db.MaxRunInput + 1, Dial: queuePolicy().Dial})
	if err != nil {
		return nil, err
	}
	consumer, err := connection.Consume(natsstream.Settings{
		Stream: trigger.Stream, Name: "norix-" + trigger.ID, Subject: trigger.Subject, From: trigger.CreatedAt, Batch: queueAtMax, AnswerIn: time.Minute, ForgetAfter: 30 * 24 * time.Hour,
	})
	if err != nil {
		connection.Close()
		return nil, err
	}
	return &natsQueue{connection, consumer, trigger.Stream}, nil
}

func (q *natsQueue) close() { q.connection.Close() }

func (q *natsQueue) next(ctx context.Context) ([]queueMessage, error) {
	got, err := q.consumer.Next(queueWait)
	if err != nil {
		return nil, err
	}
	out := make([]queueMessage, len(got))
	for i, one := range got {
		out[i] = queueMessage{
			// A stream that was deleted and made again counts from 1.
			id: fmt.Sprintf("nats:%s:%.20s:%.20s", q.stream, one.Sequence, one.Time), data: one.Data, done: one.Done, back: one.Back, drop: one.Drop,
		}
	}
	return out, ctx.Err()
}
