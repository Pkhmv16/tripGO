package create

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/codes"

	"github.com/Pkhmv16/tripGO/internal/domain/trip"
	"github.com/Pkhmv16/tripGO/internal/model"
)

func (uc *Usecase) CreateTripFromCommand(ctx context.Context, commandID string, params model.CreateTripParams) (result *trip.Trip, created bool, err error) {
	ctx, span := uc.tracer.Start(ctx, "trip.create_from_command")
	defer span.End()
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "create trip from command failed")
		}
	}()
	id, parseErr := uuid.Parse(commandID)
	if parseErr != nil || id == uuid.Nil {
		return nil, false, &trip.ValidationError{Field: "command_id", Reason: "must be a non-zero UUID"}
	}
	if err := params.Validate(); err != nil {
		return nil, false, err
	}
	commandID = id.String()
	params.IdempotencyKey = nil
	err = uc.txManager.Do(ctx, func(ctx context.Context) error {
		existingID, err := uc.commands.FindForCreate(ctx, commandID)
		if err != nil {
			return err
		}
		if existingID != nil {
			result, err = uc.tripRepo.Get(ctx, *existingID)
			return err
		}
		result, err = uc.insertTrip(ctx, params, nil)
		if err != nil {
			return err
		}
		if err := uc.commands.Save(ctx, commandID, result.Id); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		if !errors.Is(err, trip.ErrDriverBusy) {
			uc.logger.ErrorContext(ctx, "command trip creation failed", "command_id", commandID, "error", err)
		}
		return nil, false, err
	}
	if created {
		uc.recordCreated(ctx, result)
	}
	return result, created, nil
}
