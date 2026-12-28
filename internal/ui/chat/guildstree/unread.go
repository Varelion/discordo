package guildstree

import (
	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/discordo/internal/config"
	"github.com/ayn2op/ningen/v3"
)

// unreadOpts are the options every unread check in the tree shares: a channel in a muted category
// still shows its posts, as only muting the channel itself puts them away.
var unreadOpts = ningen.UnreadOpts{IncludeMutedCategories: true}

// unreadIndication reports whether channel holds posts that were not read, working the verdict out
// again for a thread, which ningen always reads as read: Discord sends no read state for a thread
// until it is opened, and ningen counts a thread the user has not joined as muted.
func (m Model) unreadIndication(channel discord.Channel) ningen.UnreadIndication {
	indication := m.state.ChannelIsUnread(channel.ID, unreadOpts)
	if indication != ningen.ChannelRead || !channel.Type.IsThread() {
		return indication
	}

	if m.threadIsMuted(channel) {
		return ningen.ChannelRead
	}

	// Without a read state, only the setting tells a thread holding posts apart from a read one.
	readState := m.state.ReadState.ReadState(channel.ID)
	if readState == nil {
		neverOpened := m.cfg.UI.GuildsTree.UnreadThreads.ThreadUnread == config.ThreadUnreadAnyMessage
		return indicationOf(neverOpened && channel.LastMessageID.IsValid())
	}

	lastID := m.state.LastMessage(channel.ID)
	return indicationOf(lastID.IsValid() && readState.LastMessageID < lastID)
}

// threadIsMuted reports whether the user muted thread or the channel it is in. Unlike ningen, a
// thread they have not joined is not muted: the tree lists it, so it still shows its posts.
func (m Model) threadIsMuted(thread discord.Channel) bool {
	if m.state.MutedState.Channel(thread.ID) {
		return true
	}

	if thread.ThreadMember != nil && thread.ThreadMember.Muted {
		return true
	}

	// The channel a thread is in is never a thread itself, so this does not come back here.
	return m.state.ChannelIsMuted(thread.ParentID, unreadOpts)
}

// channelIndication returns the unread indication of channel together with the threads in it, which
// stay out of sight until it is opened and would otherwise show their posts nowhere.
func (m Model) channelIndication(channel discord.Channel) ningen.UnreadIndication {
	indication := m.unreadIndication(channel)
	if indication == ningen.ChannelMentioned || channel.Type.IsThread() {
		return indication
	}

	for _, thread := range m.threadsIn(channel) {
		indication = max(indication, m.unreadIndication(thread))
	}

	return indication
}

// guildIndication returns the unread indication of the guild, counting the threads in it that ningen
// reads as read.
func (m Model) guildIndication(guildID discord.GuildID) ningen.UnreadIndication {
	indication := m.state.GuildIsUnread(guildID, ningen.GuildUnreadOpts{UnreadOpts: unreadOpts})

	// A muted guild shows mentions and nothing else, which GuildIsUnread has already settled.
	if indication == ningen.ChannelMentioned || m.state.MutedState.Guild(guildID, false) {
		return indication
	}

	channels, _ := m.state.Cabinet.Channels(guildID)
	for _, channel := range channels {
		if channel.Type.IsThread() {
			indication = max(indication, m.unreadIndication(channel))
		}
	}

	return indication
}

// threadsIn returns the threads of channel.
func (m Model) threadsIn(channel discord.Channel) []discord.Channel {
	if !channel.GuildID.IsValid() {
		return nil
	}

	var threads []discord.Channel
	channels, _ := m.state.Cabinet.Channels(channel.GuildID)
	for _, candidate := range channels {
		if candidate.ParentID == channel.ID && candidate.Type.IsThread() {
			threads = append(threads, candidate)
		}
	}

	return threads
}

func indicationOf(unread bool) ningen.UnreadIndication {
	if unread {
		return ningen.ChannelUnread
	}

	return ningen.ChannelRead
}
