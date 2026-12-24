//go:build integration

package integration_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	domainChat "github.com/D1sordxr/arcane-chat-backend/internal/domain/chat"
	domainMessage "github.com/D1sordxr/arcane-chat-backend/internal/domain/message"
	domainOutbox "github.com/D1sordxr/arcane-chat-backend/internal/domain/outbox"
	domainUser "github.com/D1sordxr/arcane-chat-backend/internal/domain/user"
)

func TestPostgresUserStoreLifecycleAndConstraints(t *testing.T) {
	resetState(t)

	_, userStore, _, _, _ := newStores()
	ctx := t.Context()

	bob := mustSaveUser(t, userStore, "bob", "bob@example.com")
	alice := mustSaveUser(t, userStore, "alice", "alice@example.com")

	dup := domainUser.NewUser(uuid.New(), "alice2", alice.Email, []byte("pw"))
	if err := userStore.Save(ctx, dup); !errors.Is(err, domainUser.ErrAlreadyExists) {
		t.Fatalf("duplicate email Save() err = %v, want %v", err, domainUser.ErrAlreadyExists)
	}

	gotByID, err := userStore.ByID(ctx, alice.UserID)
	if err != nil {
		t.Fatalf("ByID() err = %v", err)
	}
	if gotByID.Username != "alice" || gotByID.Email != alice.Email {
		t.Errorf("ByID() = %+v", gotByID)
	}

	if _, err = userStore.ByID(ctx, uuid.New()); !errors.Is(err, domainUser.ErrDoesNotExist) {
		t.Fatalf("missing ByID() err = %v, want %v", err, domainUser.ErrDoesNotExist)
	}

	gotByEmail, err := userStore.ByEmail(ctx, "bob@example.com")
	if err != nil {
		t.Fatalf("ByEmail() err = %v", err)
	}
	if gotByEmail.UserID != bob.UserID {
		t.Errorf("ByEmail().UserID = %s, want %s", gotByEmail.UserID, bob.UserID)
	}

	if _, err = userStore.ByEmail(ctx, "missing@example.com"); !errors.Is(err, domainUser.ErrDoesNotExist) {
		t.Fatalf("missing ByEmail() err = %v, want %v", err, domainUser.ErrDoesNotExist)
	}

	all, err := userStore.All(ctx)
	if err != nil {
		t.Fatalf("All() err = %v", err)
	}
	if len(all) != 2 || all[0].Username != "alice" || all[1].Username != "bob" {
		t.Errorf("All() = %+v, want [alice, bob]", all)
	}

	if err = userStore.ValidateByID(ctx, alice.UserID); err != nil {
		t.Errorf("ValidateByID(alice) err = %v", err)
	}
	if err = userStore.ValidateByID(ctx, uuid.New()); !errors.Is(err, domainUser.ErrDoesNotExist) {
		t.Errorf("ValidateByID(missing) err = %v, want %v", err, domainUser.ErrDoesNotExist)
	}

	if err = userStore.ValidateMultiple(ctx, []uuid.UUID{alice.UserID, bob.UserID}); err != nil {
		t.Errorf("ValidateMultiple(valid) err = %v", err)
	}
	if err = userStore.ValidateMultiple(ctx, []uuid.UUID{alice.UserID, uuid.New()}); !errors.Is(err, domainUser.ErrNotAllExist) {
		t.Errorf("ValidateMultiple(missing) err = %v, want %v", err, domainUser.ErrNotAllExist)
	}
}

func mustSaveVoiceTx(
	t *testing.T,
	data domainMessage.SaveVoiceData,
) (domainMessage.Message, bool) {
	t.Helper()

	txMgr, _, _, msgStore, _ := newStores()
	var (
		saved   domainMessage.Message
		created bool
	)
	if err := txMgr.WithTransaction(t.Context(), func(txCtx context.Context) error {
		var err error
		saved, created, err = msgStore.SaveVoice(txCtx, data)
		return err
	}); err != nil {
		t.Fatalf("SaveVoice() err = %v", err)
	}

	return saved, created
}

func TestPostgresMessageStoreTextAndVoiceIdempotency(t *testing.T) {
	resetState(t)

	txMgr, userStore, chatStore, msgStore, _ := newStores()
	ctx := t.Context()

	alice := mustSaveUser(t, userStore, "alice", "alice@example.com")
	bob := mustSaveUser(t, userStore, "bob", "bob@example.com")
	chatID := mustCreateChat(t, txMgr, chatStore, "general", alice.UserID, bob.UserID)

	textKey := uuid.New()
	first, created, err := msgStore.Save(ctx, domainMessage.Message{
		UserID:         alice.UserID,
		ChatID:         chatID,
		Content:        "hello",
		IdempotencyKey: textKey,
	})
	if err != nil || !created || first.ID == 0 {
		t.Fatalf("first Save() = (%+v, %v, %v)", first, created, err)
	}

	dup, created, err := msgStore.Save(ctx, domainMessage.Message{
		UserID:         alice.UserID,
		ChatID:         chatID,
		Content:        "hello retry",
		IdempotencyKey: textKey,
	})
	if err != nil || created || dup.ID != first.ID || dup.Content != "hello" {
		t.Fatalf("duplicate Save() = (%+v, %v, %v), want existing id=%d", dup, created, err, first.ID)
	}

	otherUserMsg, created, err := msgStore.Save(ctx, domainMessage.Message{
		UserID:         bob.UserID,
		ChatID:         chatID,
		Content:        "same key different user",
		IdempotencyKey: textKey,
	})
	if err != nil || !created || otherUserMsg.ID == first.ID {
		t.Fatalf("different user Save() = (%+v, %v, %v)", otherUserMsg, created, err)
	}

	voiceKey := uuid.New()
	voiceMsg, created := mustSaveVoiceTx(t, domainMessage.SaveVoiceData{
		UserID:          alice.UserID,
		ChatID:          chatID,
		ObjectKey:       chatID.String() + "/voice-1",
		DurationSeconds: 14,
		Waveform:        []byte{1, 2, 3, 4},
		IdempotencyKey:  voiceKey,
	})
	if !created || voiceMsg.ID == 0 || voiceMsg.Voice == nil {
		t.Fatalf("first SaveVoice() = (%+v, %v)", voiceMsg, created)
	}

	voiceDup, created := mustSaveVoiceTx(t, domainMessage.SaveVoiceData{
		UserID:          alice.UserID,
		ChatID:          chatID,
		ObjectKey:       chatID.String() + "/voice-retry",
		DurationSeconds: 99,
		IdempotencyKey:  voiceKey,
	})
	if created || voiceDup.ID != voiceMsg.ID || voiceDup.Voice == nil || voiceDup.Voice.DurationSeconds != 14 {
		t.Fatalf("duplicate SaveVoice() = (%+v, %v)", voiceDup, created)
	}
}

func TestPostgresMessageStoreCursorPagination(t *testing.T) {
	resetState(t)

	txMgr, userStore, chatStore, msgStore, _ := newStores()
	ctx := t.Context()

	alice := mustSaveUser(t, userStore, "alice", "alice@example.com")
	bob := mustSaveUser(t, userStore, "bob", "bob@example.com")
	chatID := mustCreateChat(t, txMgr, chatStore, "general", alice.UserID, bob.UserID)

	m1, _, err := msgStore.Save(ctx, domainMessage.Message{
		UserID: alice.UserID, ChatID: chatID, Content: "first", IdempotencyKey: uuid.New(),
	})
	if err != nil {
		t.Fatalf("Save m1: %v", err)
	}
	m2, _, err := msgStore.Save(ctx, domainMessage.Message{
		UserID: bob.UserID, ChatID: chatID, Content: "second", IdempotencyKey: uuid.New(),
	})
	if err != nil {
		t.Fatalf("Save m2: %v", err)
	}
	m3, _ := mustSaveVoiceTx(t, domainMessage.SaveVoiceData{
		UserID: alice.UserID, ChatID: chatID, ObjectKey: chatID.String() + "/v3", DurationSeconds: 14, IdempotencyKey: uuid.New(),
	})

	page1, err := msgStore.List(ctx, domainMessage.ReadFilter{ChatID: chatID, Limit: 2})
	if err != nil {
		t.Fatalf("List(page1) err = %v", err)
	}
	if len(page1) != 2 || page1[0].ID != m3.ID || page1[0].Type != domainMessage.TypeVoice || page1[0].Voice == nil || page1[0].Voice.DurationSeconds != 14 {
		t.Fatalf("page1[0] = %+v, want voice id=%d", page1, m3.ID)
	}
	if page1[1].ID != m2.ID || page1[1].Text != "second" {
		t.Errorf("page1[1] = %+v, want m2", page1[1])
	}

	page2, err := msgStore.List(ctx, domainMessage.ReadFilter{
		ChatID: chatID,
		Limit:  2,
		Cursor: page1[len(page1)-1].ID,
	})
	if err != nil {
		t.Fatalf("List(page2) err = %v", err)
	}
	if len(page2) != 1 || page2[0].ID != m1.ID || page2[0].Text != "first" {
		t.Errorf("page2 = %+v, want only m1 id=%d", page2, m1.ID)
	}
}

func TestPostgresChatStorePreviewsSortingAndParticipants(t *testing.T) {
	resetState(t)

	txMgr, userStore, chatStore, _, _ := newStores()
	ctx := t.Context()

	alice := mustSaveUser(t, userStore, "alice", "alice@example.com")
	bob := mustSaveUser(t, userStore, "bob", "bob@example.com")
	charlie := mustSaveUser(t, userStore, "charlie", "charlie@example.com")

	olderChat := mustCreateChat(t, txMgr, chatStore, "older", alice.UserID, bob.UserID)
	time.Sleep(10 * time.Millisecond)
	newerEmptyChat := mustCreateChat(t, txMgr, chatStore, "newer-empty", alice.UserID, bob.UserID)

	if err := chatStore.AddMember(ctx, olderChat, charlie.UserID); err != nil {
		t.Fatalf("AddMember() err = %v", err)
	}

	isMember, err := chatStore.IsMember(ctx, olderChat, charlie.UserID)
	if err != nil || !isMember {
		t.Fatalf("IsMember(charlie) = (%v, %v), want (true, nil)", isMember, err)
	}
	notMember, err := chatStore.IsMember(ctx, newerEmptyChat, charlie.UserID)
	if err != nil || notMember {
		t.Fatalf("IsMember(charlie, newerEmptyChat) = (%v, %v), want (false, nil)", notMember, err)
	}

	chatIDs, err := userStore.ChatIDs(ctx, alice.UserID)
	if err != nil || len(chatIDs) != 2 {
		t.Fatalf("ChatIDs(alice) = (%v, %v), want 2 chats", chatIDs, err)
	}

	previewsBefore, err := chatStore.Previews(ctx, alice.UserID)
	if err != nil {
		t.Fatalf("Previews(before) err = %v", err)
	}
	if len(previewsBefore) != 2 || previewsBefore[0].ChatID != newerEmptyChat || previewsBefore[1].ChatID != olderChat {
		t.Fatalf("Previews(before) order = [%s, %s], want [%s, %s]",
			previewsBefore[0].ChatID, previewsBefore[1].ChatID, newerEmptyChat, olderChat)
	}

	time.Sleep(10 * time.Millisecond)
	mustSaveVoiceTx(t, domainMessage.SaveVoiceData{
		UserID:          bob.UserID,
		ChatID:          olderChat,
		ObjectKey:       olderChat.String() + "/v1",
		DurationSeconds: 7,
		Waveform:        []byte{5, 6},
		IdempotencyKey:  uuid.New(),
	})

	previewsAfter, err := chatStore.Previews(ctx, alice.UserID)
	if err != nil {
		t.Fatalf("Previews(after) err = %v", err)
	}
	if previewsAfter[0].ChatID != olderChat || previewsAfter[0].LastMessage.Voice == nil || previewsAfter[0].LastMessage.Voice.DurationSeconds != 7 {
		t.Fatalf("top preview after voice = %+v", previewsAfter[0])
	}
	if previewsAfter[1].LastMessage.SenderID != uuid.Nil {
		t.Errorf("empty chat unexpectedly has LastMessage = %+v", previewsAfter[1].LastMessage)
	}

	participantsByChat, err := chatStore.BatchParticipants(ctx, []uuid.UUID{olderChat, newerEmptyChat})
	if err != nil {
		t.Fatalf("BatchParticipants() err = %v", err)
	}
	gotNames := make([]string, 0, len(participantsByChat[olderChat]))
	for _, p := range participantsByChat[olderChat] {
		gotNames = append(gotNames, p.Username)
	}
	if !slices.Equal(gotNames, []string{"alice", "bob", "charlie"}) {
		t.Errorf("olderChat participants = %v, want [alice bob charlie]", gotNames)
	}
}

func TestPostgresOutboxClaimPendingSkipLockedAndMarkProcessed(t *testing.T) {
	resetState(t)

	txMgr, _, _, _, outboxStore := newStores()
	ctx := t.Context()

	ids := make([]uuid.UUID, 0, 4)
	entities := []domainOutbox.EntityName{
		domainOutbox.EntityMessage,
		domainOutbox.EntityMessage,
		domainOutbox.EntityChatMemberAdded,
		domainOutbox.EntityMessage,
	}
	for _, entity := range entities {
		id := uuid.New()
		ids = append(ids, id)
		if err := outboxStore.Save(ctx, domainOutbox.Outbox{
			OutboxID:   id,
			EntityName: entity,
			Status:     domainOutbox.StatusPending,
			Payload:    []byte(`{"ok":true}`),
		}); err != nil {
			t.Fatalf("Save outbox: %v", err)
		}
		time.Sleep(2 * time.Millisecond)
	}

	targetEntities := []domainOutbox.EntityName{
		domainOutbox.EntityMessage,
		domainOutbox.EntityChatMemberAdded,
	}

	tx1Claimed := make(chan []domainOutbox.Outbox, 1)
	releaseTx1 := make(chan struct{})
	tx1Err := make(chan error, 1)

	go func() {
		tx1Err <- txMgr.WithTransaction(ctx, func(txCtx context.Context) error {
			batch, err := outboxStore.ClaimPending(txCtx, targetEntities, 2)
			if err != nil {
				return err
			}
			tx1Claimed <- batch
			<-releaseTx1

			processed := make([]uuid.UUID, 0, len(batch))
			for _, rec := range batch {
				processed = append(processed, rec.OutboxID)
			}
			return outboxStore.MarkProcessed(txCtx, processed)
		})
	}()

	batch1 := <-tx1Claimed

	var batch2 []domainOutbox.Outbox
	if err := txMgr.WithTransaction(ctx, func(txCtx context.Context) error {
		var err error
		batch2, err = outboxStore.ClaimPending(txCtx, targetEntities, 2)
		if err != nil {
			return err
		}
		processed := make([]uuid.UUID, 0, len(batch2))
		for _, rec := range batch2 {
			processed = append(processed, rec.OutboxID)
		}
		return outboxStore.MarkProcessed(txCtx, processed)
	}); err != nil {
		close(releaseTx1)
		t.Fatalf("tx2 err = %v", err)
	}

	close(releaseTx1)
	if err := <-tx1Err; err != nil {
		t.Fatalf("tx1 err = %v", err)
	}

	if len(batch1) != 2 || len(batch2) != 2 {
		t.Fatalf("claimed lengths = (%d, %d), want (2, 2)", len(batch1), len(batch2))
	}

	seen := make(map[uuid.UUID]struct{}, 4)
	for _, rec := range append(batch1, batch2...) {
		if _, dup := seen[rec.OutboxID]; dup {
			t.Fatalf("SKIP LOCKED overlap on outbox id %s", rec.OutboxID)
		}
		seen[rec.OutboxID] = struct{}{}
	}
	for _, id := range ids {
		if _, ok := seen[id]; !ok {
			t.Errorf("outbox id %s was not claimed", id)
		}
	}

	var remaining []domainOutbox.Outbox
	if err := txMgr.WithTransaction(ctx, func(txCtx context.Context) error {
		var err error
		remaining, err = outboxStore.ClaimPending(txCtx, targetEntities, 10)
		return err
	}); err != nil {
		t.Fatalf("final ClaimPending err = %v", err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining pending = %d, want 0", len(remaining))
	}
}

func TestPostgresChatStoreAddMemberReportsDuplicate(t *testing.T) {
	resetState(t)

	txMgr, userStore, chatStore, _, _ := newStores()
	alice := mustSaveUser(t, userStore, "alice", "alice@example.com")
	bob := mustSaveUser(t, userStore, "bob", "bob@example.com")
	carol := mustSaveUser(t, userStore, "carol", "carol@example.com")
	chatID := mustCreateChat(t, txMgr, chatStore, "general", alice.UserID, bob.UserID)

	if err := chatStore.AddMember(t.Context(), chatID, carol.UserID); err != nil {
		t.Fatalf("first AddMember() err = %v", err)
	}
	if err := chatStore.AddMember(t.Context(), chatID, carol.UserID); !errors.Is(err, domainChat.ErrMemberExists) {
		t.Fatalf("second AddMember() err = %v, want %v", err, domainChat.ErrMemberExists)
	}
}
