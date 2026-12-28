package guildstree

import (
	"errors"
	"slices"
	"testing"

	"github.com/ayn2op/arikawa/v3/discord"
	"github.com/ayn2op/arikawa/v3/gateway"
	"github.com/ayn2op/arikawa/v3/state"
	"github.com/ayn2op/arikawa/v3/state/store/defaultstore"
	"github.com/ayn2op/discordo/internal/config"
	"github.com/ayn2op/discordo/internal/ui"
	"github.com/ayn2op/ningen/v3"
	"github.com/ayn2op/ningen/v3/states/read"
	"github.com/ayn2op/tview"
	"github.com/ayn2op/tview/tree"
)

// The guild a thread test lays out: a category holding a text channel with two threads and one with
// none. A thread carries no position, as Discord sends none, which sorts it before the channel it is in.
var (
	threadGuildID = discord.GuildID(7)
	category      = discord.Channel{ID: 1, Name: "chat", Type: discord.GuildCategory, GuildID: threadGuildID, Position: 1}
	textChannel   = discord.Channel{ID: 2, Name: "general", Type: discord.GuildText, GuildID: threadGuildID, ParentID: category.ID, Position: 2}
	quietChannel  = discord.Channel{ID: 3, Name: "quiet", Type: discord.GuildText, GuildID: threadGuildID, ParentID: category.ID, Position: 3}
	firstThread   = discord.Channel{ID: 4, Name: "release", Type: discord.GuildPublicThread, GuildID: threadGuildID, ParentID: textChannel.ID}
	secondThread  = discord.Channel{ID: 5, Name: "triage", Type: discord.GuildPrivateThread, GuildID: threadGuildID, ParentID: textChannel.ID}
)

// threadTree returns a tree holding the guild's channels, and the node of channel in it.
// The user owns the guild, so every channel is one they may view.
func threadTree(t *testing.T, channel discord.Channel) (Model, *tree.Node) {
	t.Helper()
	s := ningen.FromState(state.NewWithStore("", defaultstore.New()))
	me := discord.User{ID: 2}
	guild := discord.Guild{ID: threadGuildID, Name: "guild", OwnerID: me.ID}
	channels := []discord.Channel{category, textChannel, quietChannel, firstThread, secondThread}
	err := errors.Join(
		s.MyselfSet(me, false),
		s.GuildSet(&guild, false),
		s.MemberSet(guild.ID, &discord.Member{User: me}, false),
		s.RoleSet(guild.ID, &discord.Role{ID: discord.RoleID(guild.ID)}, false),
	)
	for _, c := range channels {
		err = errors.Join(err, s.ChannelSet(&c, false))
	}
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	m := NewModel(&cfg, s)
	m.createGuildNode(m.root, guild)
	// The tree is filled from the sorted list, as expanding the guild does.
	ui.SortGuildChannels(channels)
	m.createChannelNodes(m.root.Children()[0], channels)

	node := m.channelNodes[channel.ID]
	if node == nil {
		t.Fatalf("the tree has no node for %q", channel.Name)
	}

	return m, node
}

func TestModelSelectChannelWithThreads(t *testing.T) {
	t.Run("opening the channel loads its messages and lists its threads", func(t *testing.T) {
		m, node := threadTree(t, textChannel)
		if node.Expanded() {
			t.Fatal("the threads are listed before the channel is opened")
		}

		if command := m.selectNode(node); command == nil {
			t.Fatal("selecting a channel with threads did not load its messages")
		}

		// Threads carry no position, so the list is compared without one.
		got, want := names(node), []string{"› release", "› triage"}
		slices.Sort(got)
		if !equal(got, want) {
			t.Fatalf("threads = %q, want %q", got, want)
		}
		if !node.Expanded() {
			t.Fatal("the threads were not listed")
		}
	})

	t.Run("reopening the channel keeps its threads listed", func(t *testing.T) {
		m, node := threadTree(t, textChannel)
		m.selectNode(node)

		if command := m.selectNode(node); command == nil {
			t.Fatal("selecting the channel a second time did not load its messages")
		}
		if !node.Expanded() {
			t.Fatal("reopening the channel collapsed its threads")
		}
	})

	t.Run("a thread loads its own messages", func(t *testing.T) {
		m, node := threadTree(t, textChannel)
		m.selectNode(node)

		thread := m.channelNodes[firstThread.ID]
		if thread == nil {
			t.Fatal("the tree has no node for the thread")
		}
		if command := m.selectNode(thread); command == nil {
			t.Fatal("selecting a thread did not load its messages")
		}
	})

	t.Run("a channel without threads loads its messages", func(t *testing.T) {
		m, node := threadTree(t, quietChannel)
		if command := m.selectNode(node); command == nil {
			t.Fatal("selecting a channel without threads did not load its messages")
		}
	})
}

// postToThread puts a message by someone else in thread, as its arrival does: the message is stored
// and the thread carries it as its last one.
func postToThread(t *testing.T, m Model, thread discord.Channel, id discord.MessageID) {
	t.Helper()
	thread.LastMessageID = id
	message := discord.Message{ID: id, ChannelID: thread.ID, GuildID: thread.GuildID, Author: discord.User{ID: 9}}
	if err := errors.Join(
		m.state.ChannelSet(&thread, true),
		m.state.MessageSet(&message, false),
	); err != nil {
		t.Fatal(err)
	}
}

// readThread marks every post in thread up to id as read, as opening it does. The ack comes from the
// gateway so that nothing is sent to Discord.
func readThread(m Model, thread discord.Channel, id discord.MessageID) {
	m.state.State.Call(&gateway.MessageAckEvent{ChannelID: thread.ID, MessageID: id})
}

// muteChannel mutes the channel for good, as the settings of the guild carrying the override do.
func muteChannel(m Model, channelID discord.ChannelID) {
	m.state.State.Call(&gateway.UserGuildSettingsUpdateEvent{
		UserGuildSetting: gateway.UserGuildSetting{
			GuildID:          threadGuildID,
			ChannelOverrides: []gateway.UserChannelOverride{{ChannelID: channelID, Muted: true}},
		},
	})
}

// refreshThread styles the tree as the read state of thread changing does.
func refreshThread(m Model, thread discord.Channel) {
	m.refreshReadState(&read.UpdateEvent{
		ReadState: gateway.ReadState{ChannelID: thread.ID},
		GuildID:   thread.GuildID,
	})
}

// nodeStyle returns the style of the name of node, which is its first span.
func nodeStyle(node *tree.Node) tview.Style {
	return node.Spans()[0].Style
}

func TestModelThreadUnread(t *testing.T) {
	t.Run("a post in a thread makes it unread", func(t *testing.T) {
		m, node := threadTree(t, firstThread)
		postToThread(t, m, firstThread, 10)

		refreshThread(m, firstThread)

		if got, want := nodeStyle(node), unreadStyle(ningen.ChannelUnread); got != want {
			t.Errorf("thread style = %v, want the unread %v", got, want)
		}
	})

	t.Run("a thread read once is unread again by a newer post", func(t *testing.T) {
		m, node := threadTree(t, firstThread)
		postToThread(t, m, firstThread, 10)
		// Opening the thread reads it, which is what leaves a read state behind.
		readThread(m, firstThread, 10)
		postToThread(t, m, firstThread, 11)

		refreshThread(m, firstThread)

		if got, want := nodeStyle(node), unreadStyle(ningen.ChannelUnread); got != want {
			t.Errorf("thread style = %v, want the unread %v", got, want)
		}
	})

	t.Run("a thread never opened stays read where only opened ones are marked", func(t *testing.T) {
		m, node := threadTree(t, firstThread)
		m.cfg.UI.GuildsTree.UnreadThreads = config.ThreadUnreadWrapper{ThreadUnread: config.ThreadUnreadSinceOpened}
		postToThread(t, m, firstThread, 10)

		refreshThread(m, firstThread)

		if got, want := nodeStyle(node), unreadStyle(ningen.ChannelRead); got != want {
			t.Errorf("thread style = %v, want the read %v", got, want)
		}
	})

	t.Run("a muted thread stays read", func(t *testing.T) {
		m, node := threadTree(t, firstThread)
		muteChannel(m, firstThread.ID)
		postToThread(t, m, firstThread, 10)

		refreshThread(m, firstThread)

		if got, want := nodeStyle(node), unreadStyle(ningen.ChannelRead); got != want {
			t.Errorf("thread style = %v, want the read %v", got, want)
		}
	})

	t.Run("a thread in a muted channel stays read", func(t *testing.T) {
		m, node := threadTree(t, firstThread)
		muteChannel(m, textChannel.ID)
		postToThread(t, m, firstThread, 10)

		refreshThread(m, firstThread)

		if got, want := nodeStyle(node), unreadStyle(ningen.ChannelRead); got != want {
			t.Errorf("thread style = %v, want the read %v", got, want)
		}
	})

	t.Run("a thread whose posts were all read stays read", func(t *testing.T) {
		m, node := threadTree(t, firstThread)
		postToThread(t, m, firstThread, 10)
		readThread(m, firstThread, 10)

		refreshThread(m, firstThread)

		if got, want := nodeStyle(node), unreadStyle(ningen.ChannelRead); got != want {
			t.Errorf("thread style = %v, want the read %v", got, want)
		}
	})

	t.Run("the channel a thread is in and its guild are unread too", func(t *testing.T) {
		m, _ := threadTree(t, firstThread)
		postToThread(t, m, firstThread, 10)

		refreshThread(m, firstThread)

		unread := unreadStyle(ningen.ChannelUnread)
		if got := nodeStyle(m.channelNodes[textChannel.ID]); got != unread {
			t.Errorf("channel style = %v, want the unread %v", got, unread)
		}
		if got := nodeStyle(m.guildNodes[threadGuildID]); got != unread {
			t.Errorf("guild style = %v, want the unread %v", got, unread)
		}
		if got, want := nodeStyle(m.channelNodes[quietChannel.ID]), unreadStyle(ningen.ChannelRead); got != want {
			t.Errorf("the style of a channel without threads = %v, want the read %v", got, want)
		}
	})
}
