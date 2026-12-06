package service

import (
	"context"
	"encoding/json"

	"github.com/n1x9s/gpb/internal/domain"
	"github.com/n1x9s/gpb/internal/repository/postgres"
)

// The idempotency record and the business change commit together.
func command[T any](ctx context.Context, db postgres.Transactions, req domain.Request, input any, apply func(postgres.Tx) (T, error)) (T, error) {
	var result T
	data, err := json.Marshal(input)
	if err != nil {
		return result, err
	}
	hash := domain.Digest(data)
	err = db.WithinTx(ctx, func(tx postgres.Tx) error {
		if req.Key != "" {
			previous, reply, found, e := tx.LockKey(ctx, req.User.ID, req.Operation, req.Key)
			if e != nil {
				return e
			}
			if found {
				if previous != hash {
					return domain.NewError(domain.Conflict, "idempotency_conflict", "Этот ключ уже использован для другого запроса.")
				}
				return json.Unmarshal(reply.Body, &result)
			}
		}
		var e error
		result, e = apply(tx)
		if e != nil || req.Key == "" {
			return e
		}
		encoded, e := json.Marshal(result)
		if e != nil {
			return e
		}
		return tx.SaveKey(ctx, req.User.ID, req.Operation, req.Key, hash, domain.Reply{Status: req.ResponseCode, Body: encoded})
	})
	return result, err
}

func audit(ctx context.Context, tx postgres.Tx, r domain.Request, initiative, version, run, name, message string, details any) error {
	return tx.Audit(ctx, domain.Event{Initiative: initiative, Version: version, Run: run, Actor: r.User.ID, Request: r.RequestID, Name: name, Message: message, Details: details})
}
