package natsstream

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Consumer is the place of Norix in a stream. The server remembers it.
type Consumer struct {
	conn         *Conn
	stream, name string
	batch, left  int // Of what it asked for, and did not come yet.
	pullReply    string
}

// Settings of a Consumer. Without Subject, it gets all of them.
type Settings struct {
	Stream, Name, Subject string
	From                  time.Time
	Batch                 int
	AnswerIn              time.Duration // Without an answer in this time, a message comes again.
	ForgetAfter           time.Duration // When nobody reads.
}

// Consume makes the consumer, or goes on with the one that is there.
func (c *Conn) Consume(s Settings) (*Consumer, error) {
	if s.Stream == "" || strings.ContainsAny(s.Stream+s.Name, ". *>\t\r\n") {
		return nil, errors.New("the name of a stream has no spaces or dots")
	}
	var stream struct {
		Config struct {
			Retention string `json:"retention"`
		} `json:"config"`
	}
	if err := c.API("STREAM.INFO."+s.Stream, nil, &stream); err != nil {
		return nil, fmt.Errorf("the stream %s: %w", s.Stream, err)
	}
	config := map[string]any{
		"name": s.Name, "durable_name": s.Name, "description": "Norix reads it to start sandboxes", "ack_policy": "explicit", "ack_wait": s.AnswerIn, "replay_policy": "instant",
		"max_ack_pending": 2 * s.Batch, "inactive_threshold": s.ForgetAfter, "deliver_policy": "by_start_time", "opt_start_time": s.From.UTC().Format(time.RFC3339Nano),
	}
	if stream.Config.Retention == "workqueue" { // It does not permit to start in the middle.
		config["deliver_policy"] = "all"
		delete(config, "opt_start_time")
	}
	method := "CONSUMER.CREATE." + s.Stream + "." + s.Name
	if s.Subject != "" {
		config["filter_subject"] = s.Subject
		method += "." + s.Subject
	}
	if err := c.API(method, map[string]any{"stream_name": s.Stream, "config": config}, nil); err != nil {
		return nil, fmt.Errorf("the stream %s does not let Norix read: %w", s.Stream, err)
	}
	return &Consumer{conn: c, stream: s.Stream, name: s.Name, batch: s.Batch}, nil
}

// Delivery is a message that waits for an answer.
type Delivery struct {
	Message
	Sequence, Time string // Its place in the stream, which is the same when it comes again.
	consumer       *Consumer
}

// Next returns what there is, and waits up to `wait` for something. Nothing, and no error: there is nothing now.
func (q *Consumer) Next(wait time.Duration) ([]Delivery, error) {
	c := q.conn
	if q.left == 0 {
		c.count++
		q.pullReply, q.left = c.inbox+"."+strconv.Itoa(c.count), q.batch
		ask, err := json.Marshal(map[string]any{"batch": q.batch, "expires": wait})
		if err != nil {
			return nil, err
		}
		if err := c.publish("$JS.API.CONSUMER.MSG.NEXT."+q.stream+"."+q.name, q.pullReply, ask); err != nil {
			return nil, err
		}
	}
	var out []Delivery
	take := func(m Message) error {
		if !strings.HasPrefix(m.Reply, "$JS.ACK.") {
			if m.Subject == q.pullReply && m.status != "" { // 404 and 408: there are no more. 409: the consumer is not there.
				q.left = 0
				if strings.HasPrefix(m.status, "409") {
					return errors.New(short(strings.TrimPrefix(m.status, "409")))
				}
			}
			return nil
		}
		// $JS.ACK.<stream>.<consumer>.<times>.<place>.<place here>.<time>.<left>, and with an account two more parts before
		// the stream, and perhaps one at the end.
		parts := strings.Split(m.Reply, ".")
		at := 2
		if len(parts) >= 11 {
			at = 4
		}
		if len(parts) < at+7 || parts[at] != q.stream || parts[at+1] != q.name {
			return nil
		}
		q.left = max(q.left-1, 0)
		out = append(out, Delivery{Message: m, Sequence: parts[at+3], Time: parts[at+5], consumer: q})
		return nil
	}
	for _, m := range c.queued {
		if err := take(m); err != nil {
			return nil, err
		}
	}
	c.queued = nil
	for until := time.Now().Add(wait + answerTime/3); len(out) == 0 || c.in.Buffered() > 0 && len(out) < q.batch; {
		if len(out) == 0 && q.left == 0 {
			return nil, nil
		}
		m, err := c.receive(until)
		if err != nil { // Also without a word: the server always says when the time of what we asked for ends.
			return nil, err
		}
		if err := take(m); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Done waits until the server knows it.
func (d Delivery) Done() error {
	_, err := d.consumer.conn.Request(d.Reply, []byte("+ACK"))
	return err
}

// Back leaves it for later.
func (d Delivery) Back(wait time.Duration) error {
	return d.consumer.conn.publish(d.Reply, "", fmt.Appendf(nil, `-NAK {"delay": %d}`, wait.Nanoseconds()))
}

// Drop says that it never will be good.
func (d Delivery) Drop(why string) error {
	return d.consumer.conn.publish(d.Reply, "", []byte("+TERM "+short(strings.ReplaceAll(why, "\n", " "))))
}
