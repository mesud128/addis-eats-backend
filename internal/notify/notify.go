package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"math/big"
	"net/smtp"
	"sync"
	texttemplate "text/template"
	"time"
)

// Embedded Templates: Compile template definitions directly into the Go binary at build time.
// Eliminates runtime missing-template outages caused by uncopied deployment directories.
//
//go:embed templates/*.tmpl
var templateFS embed.FS

// Recipient encapsulates notification delivery targets.
type Recipient struct {
	Email string
	Phone string
	Name  string
}

// Notification defines the agnostic payload passed into the notification layer.
type Notification struct {
	To       Recipient
	Template string
	Data     map[string]any
}

// Notifier abstracts delivery mechanisms across local logs, SMTP servers, and third-party APIs.
type Notifier interface {
	Send(ctx context.Context, n Notification) error
	SendWithRetry(ctx context.Context, n Notification, key string) error
}

// Deduplicator maintains an in-memory record of sent idempotency keys to avoid sending duplicate alerts.
type Deduplicator struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// NewDeduplicator constructs a thread-safe idempotency tracking cache.
func NewDeduplicator() *Deduplicator {
	return &Deduplicator{seen: make(map[string]time.Time)}
}

// SeenOrMark checks if an idempotency key was executed within the last 24 hours.
func (d *Deduplicator) SeenOrMark(key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	if t, exists := d.seen[key]; exists && time.Since(t) < 24*time.Hour {
		return true
	}
	d.seen[key] = time.Now()
	return false
}

// LogNotifier prints simulated notification events to stdout for offline development and unit tests.
type LogNotifier struct {
	logger *slog.Logger
	dedup  *Deduplicator
}

func NewLogNotifier(logger *slog.Logger) *LogNotifier {
	return &LogNotifier{
		logger: logger,
		dedup:  NewDeduplicator(),
	}
}

func (l *LogNotifier) Send(ctx context.Context, n Notification) error {
	l.logger.Info("simulated notification send",
		"template", n.Template,
		"recipient_name", n.To.Name,
	)
	return nil
}

func (l *LogNotifier) SendWithRetry(ctx context.Context, n Notification, key string) error {
	if l.dedup.SeenOrMark(key) {
		l.logger.Info("notification skipped as duplicate", "key", key)
		return nil
	}
	return l.Send(ctx, n)
}

// SMTPNotifier sends emails over standard SMTP servers (such as MailHog or SendGrid SMTP).
type SMTPNotifier struct {
	host          string
	port          int
	username      string
	password      string
	sender        string
	htmlTemplates *template.Template
	textTemplates *texttemplate.Template
	logger        *slog.Logger
	dedup         *Deduplicator
}

// NewSMTPNotifier initializes and parses embedded email templates.
func NewSMTPNotifier(host string, port int, username, password, sender string, logger *slog.Logger) (*SMTPNotifier, error) {
	// Parse HTML templates for context-aware XSS escaping
	htmlTmpl, err := template.ParseFS(templateFS, "templates/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("failed to parse HTML templates: %w", err)
	}

	// Parse plain text templates for text and subject blocks
	textTmpl, err := texttemplate.ParseFS(templateFS, "templates/*.tmpl")
	if err != nil {
		return nil, fmt.Errorf("failed to parse text templates: %w", err)
	}

	return &SMTPNotifier{
		host:          host,
		port:          port,
		username:      username,
		password:      password,
		sender:        sender,
		htmlTemplates: htmlTmpl,
		textTemplates: textTmpl,
		logger:        logger,
		dedup:         NewDeduplicator(),
	}, nil
}

// Send renders template blocks and transmits a multipart/alternative UTF-8 email payload.
func (s *SMTPNotifier) Send(ctx context.Context, n Notification) error {
	// Render Subject block using text template
	var subjBuf bytes.Buffer
	if err := s.textTemplates.ExecuteTemplate(&subjBuf, "subject", n.Data); err != nil {
		return fmt.Errorf("failed to execute subject template: %w", err)
	}

	// Render Plain Text block using text template
	var plainBuf bytes.Buffer
	if err := s.textTemplates.ExecuteTemplate(&plainBuf, "plain", n.Data); err != nil {
		return fmt.Errorf("failed to execute plain template: %w", err)
	}

	// Render HTML block using html/template (contextual auto-escaping active)
	var htmlBuf bytes.Buffer
	if err := s.htmlTemplates.ExecuteTemplate(&htmlBuf, "html", n.Data); err != nil {
		return fmt.Errorf("failed to execute html template: %w", err)
	}

	// Construct RFC 2046 multipart/alternative email byte payload
	msg := s.buildMultipartEmail(s.sender, n.To.Email, subjBuf.String(), plainBuf.String(), htmlBuf.String())
	addr := fmt.Sprintf("%s:%d", s.host, s.port)

	var auth smtp.Auth
	if s.username != "" {
		auth = smtp.PlainAuth("", s.username, s.password, s.host)
	}

	// Deliver raw bytes to SMTP server
	if err := smtp.SendMail(addr, auth, s.sender, []string{n.To.Email}, msg); err != nil {
		return fmt.Errorf("failed to send smtp email: %w", err)
	}
	return nil
}

// SendWithRetry delivers notifications with exponential backoff, randomized jitter, and idempotency filtering.
func (s *SMTPNotifier) SendWithRetry(ctx context.Context, n Notification, key string) error {
	if s.dedup.SeenOrMark(key) {
		s.logger.Info("notification skipped as duplicate", "key", key)
		return nil
	}

	delay := 1 * time.Second
	var lastErr error

	for attempt := 1; attempt <= 4; attempt++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		err := s.Send(ctx, n)
		if err == nil {
			s.logger.Info("notification delivered successfully", "key", key, "attempt", attempt)
			return nil
		}

		lastErr = err
		if !isRetryable(err) {
			s.logger.Error("non-retryable notification failure", "err", err, "key", key)
			return err
		}

		s.logger.Warn("retrying notification send", "attempt", attempt, "err", err, "next_delay", delay)

		// Apply randomized jitter (0-200ms) to prevent thundering herd spikes
		jitter := time.Duration(cryptoRandInt(200)) * time.Millisecond
		time.Sleep(delay + jitter)
		delay *= 2
	}

	return fmt.Errorf("notification failed after 4 attempts: %w", lastErr)
}

// buildMultipartEmail generates a standard MIME multipart/alternative structure.
func (s *SMTPNotifier) buildMultipartEmail(from, to, subject, plainBody, htmlBody string) []byte {
	boundary := "----+AddisEatsBoundary" + fmt.Sprintf("%d", time.Now().UnixNano())
	var buf bytes.Buffer

	buf.WriteString(fmt.Sprintf("From: %s\r\n", from))
	buf.WriteString(fmt.Sprintf("To: %s\r\n", to))
	buf.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=\"%s\"\r\n\r\n", boundary))

	// Plain text section
	buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	buf.WriteString("Content-Type: text/plain; charset=UTF-8\r\n\r\n")
	buf.WriteString(plainBody)
	buf.WriteString("\r\n\r\n")

	// HTML section
	buf.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	buf.WriteString("Content-Type: text/html; charset=UTF-8\r\n\r\n")
	buf.WriteString(htmlBody)
	buf.WriteString("\r\n\r\n")

	buf.WriteString(fmt.Sprintf("--%s--\r\n", boundary))
	return buf.Bytes()
}

// isRetryable distinguishes transient errors (network timeouts) from permanent failures.
func isRetryable(err error) bool {
	if err == nil {
		return false
	}
	return !errors.Is(err, context.Canceled)
}

func cryptoRandInt(max int64) int64 {
	nBig, err := rand.Int(rand.Reader, big.NewInt(max))
	if err != nil {
		return 0
	}
	return nBig.Int64()
}
