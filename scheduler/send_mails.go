package scheduler

import (
	"context"
	"log"
	"time"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/privacy"
	mailer "github.com/wneessen/go-mail"

	"github.com/simpledms/simpledms/db/entmain/mail"
	"github.com/simpledms/simpledms/db/entmain/systemconfig"
	appmodel "github.com/simpledms/simpledms/model/main/app"
	mailermodel "github.com/simpledms/simpledms/model/main/mailer"
)

const (
	sendMailsInterval      = 15 * time.Second
	sendMailsErrorInterval = 1 * time.Minute
)

func (qq *Scheduler) sendMails() {
	for {
		time.Sleep(qq.sendPendingMails())
	}
}

// sendPendingMails sends one batch of pending mails and returns the pause before the next pass.
func (qq *Scheduler) sendPendingMails() time.Duration {
	// TODO in transaction or not? if so, don't forget rollback in recovery logic

	// it's fine to send password mail even if tenant is not initialized; because login
	// works without tenant, a message can be shown on dashboard

	// read in every loop to detect possible changes...
	systemConfigx, err := qq.mainDB.ReadOnlyConn.SystemConfig.
		Query().
		Order(systemconfig.ByUpdatedAt(sql.OrderDesc())).
		First(context.Background())
	if err != nil {
		log.Println(err)
		return sendMailsErrorInterval
	}

	if systemConfigx.MailerHost == "" {
		log.Println("mailer host not set, skipping mail sending")
		return sendMailsErrorInterval
	}

	mailClient, err := mailermodel.NewSMTPClient(&appmodel.MailerConfig{
		MailerHost:               systemConfigx.MailerHost,
		MailerPort:               systemConfigx.MailerPort,
		MailerUsername:           systemConfigx.MailerUsername,
		MailerPassword:           systemConfigx.MailerPassword.String(),
		MailerFrom:               systemConfigx.MailerFrom,
		MailerInsecureSkipVerify: systemConfigx.MailerInsecureSkipVerify,
		MailerUseImplicitSSLTLS:  systemConfigx.MailerUseImplicitSslTLS,
	})
	if err != nil {
		log.Println(err)
		return sendMailsErrorInterval
	}

	ctx := context.Background()
	ctx = privacy.DecisionContext(ctx, privacy.Allow)

	mails, err := qq.mainDB.ReadOnlyConn.Mail.
		Query().
		Where(
			mail.SentAtIsNil(),
			mail.LastTriedAtLT(time.Now().Add(-1*time.Hour)),
			mail.RetryCountLT(3),
		).
		Order(mail.ByLastTriedAt(sql.OrderDesc())).
		Limit(defaultSchedulerBatchSize).
		All(ctx)
	if err != nil {
		log.Println(err)
		return sendMailsErrorInterval
	}

	for _, mailx := range mails {
		err = qq.mainDB.ReadWriteConn.Mail.UpdateOneID(mailx.ID).
			SetLastTriedAt(time.Now()).
			AddRetryCount(1).
			Exec(ctx)
		if err != nil {
			log.Println(err)
			continue
		}

		message := mailer.NewMsg()

		err := message.From(systemConfigx.MailerFrom)
		if err != nil {
			log.Println(err)
			continue
		}

		receiver, err := mailx.QueryReceiver().Only(ctx)
		if err != nil {
			log.Println(err)
			continue
		}
		err = message.To(receiver.Email.String())
		if err != nil {
			log.Println(err)
			continue
		}

		message.Subject(mailx.Subject)

		// Set plain text as the main body
		message.SetBodyString(mailer.TypeTextPlain, mailx.Body)

		// If HTML body exists, add it as an alternative
		if htmlBody := mailx.HTMLBody; htmlBody != "" {
			message.AddAlternativeString(mailer.TypeTextHTML, htmlBody)
		}

		err = mailClient.DialAndSend(message)
		if err != nil {
			log.Println(err)
			continue
		}

		err = qq.mainDB.ReadWriteConn.Mail.UpdateOneID(mailx.ID).
			SetSentAt(time.Now()).
			Exec(ctx)
		if err != nil {
			log.Println(err)
			continue
		}
	}

	return sendMailsInterval
}
