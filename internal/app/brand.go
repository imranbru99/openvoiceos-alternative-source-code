// Package app contains the product modules.
package app

import "github.com/imranbru99/openvoiceos-alternative-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Roomtone", Tagline: "Give every room a voice",
	Description: "Roomtone is a self-hosted voice system for homes, shops and offices. Pair old tablets and small computers as room speakers, talk to them, send announcements and run routines by phrase or by time.",
	Repo:        "https://github.com/imranbru99/openvoiceos-alternative-source-code",
	Features: []platform.Feature{
		{Icon: "home", Title: "Any screen is a speaker", Text: "Open one page on a tablet, phone or Raspberry Pi, type the pairing code, and the room can listen and talk."},
		{Icon: "bell", Title: "Announcements", Text: "Send a message to one room or to all of them. Devices confirm what they received."},
		{Icon: "clock", Title: "Quiet hours", Text: "During quiet hours a room shows messages without sound. Urgent ones are still spoken."},
		{Icon: "bolt", Title: "Routines", Text: "One phrase or a time of day can speak, announce, change the volume and call your services."},
		{Icon: "brain", Title: "Skills by example", Text: "Write the phrases, choose an action and use blanks such as {room}. No training step."},
		{Icon: "plug", Title: "Open to your hardware", Text: "Four small web addresses are all a device needs. Build your own client in any language."},
	},
	FAQ: []platform.QA{
		{Q: "What do I need for a room?", A: "A device with a browser, a microphone and a speaker. Speech recognition needs Chrome, Edge or Safari. Without it, the device still speaks and shows messages."},
		{Q: "Is this an operating system image?", A: "No. It is a server and a browser page. You keep the system your device already runs."},
		{Q: "Where is speech recognised?", A: "In the browser of the device. Some browsers send the sound to their maker's servers. Your own client can use offline recognition and send only text."},
		{Q: "What happens when a device is offline?", A: "Messages wait for thirty minutes and are then dropped, so nobody hears yesterday's news."},
		{Q: "Is Roomtone the same as OpenVoiceOS?", A: "No. It is an independent project with its own code and has no connection to the OpenVoiceOS project."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Studio", Blurb: "For a small home.", Limits: map[string]int64{"requests": 1000, "seats": 3, "devices": 3}, Perks: []string{"3 devices", "1,000 requests a month", "3 seats"}},
		{Key: "home", Name: "House", Blurb: "For every room.", Price: 1500, Limits: map[string]int64{"requests": 30000, "seats": 10, "devices": 20}, Perks: []string{"20 devices", "30,000 requests a month", "10 seats"}},
		{Key: "site", Name: "Building", Blurb: "For shops, schools and offices.", Price: 8900, Limits: map[string]int64{"requests": -1, "seats": -1, "devices": -1}, Perks: []string{"Unlimited devices", "Unlimited requests", "Unlimited seats"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/devices", Label: "Devices", Icon: "cpu", Min: "viewer"}, {Href: "/app/rooms", Label: "Rooms", Icon: "layers", Min: "viewer"}, {Href: "/app/routines", Label: "Routines", Icon: "bolt", Min: "viewer"}, {Href: "/app/skills", Label: "Skills", Icon: "brain", Min: "viewer"},
		{Href: "/app/alarms", Label: "Timers", Icon: "clock", Min: "viewer"}, {Href: "/app/messages", Label: "Messages", Icon: "bell", Min: "viewer"}, {Href: "/app/heard", Label: "Heard", Icon: "chat", Min: "manager"},
	},
	Metrics: map[string]string{"requests": "requests"},
	Post: platform.Post{Title: "Rooms that know when to be quiet", Summary: "The best announcement is often the one that waits.",
		Body: "A speaker in every room is useful until the first message arrives at half past eleven in the evening. After that, people pull the plug.\n\nDecide on quiet hours before you decide on anything else. Then sort your messages: what may wake somebody, what may interrupt a meal and what can wait until morning. The first group should have two or three entries at most.\n\nRoomtone has quiet hours for this. Any old tablet will do as a screen to begin with, so you can try a single room first."},
	About:     []string{"Room tone is the sound a room makes when nobody speaks. We like assistants that respect it.", "Roomtone reuses screens you already own, says what needs saying and stays quiet at night."},
	DocsIntro: "Send announcements, connect your own devices and manage rooms, routines and skills.",
}
