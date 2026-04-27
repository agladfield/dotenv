#!/bin/bash

sketchybar --add event spotify_change com.spotify.client.PlaybackStateChanged

spotify_cover=(
	icon.drawing=off
	label.drawing=off
	background.image.scale=0.035
	background.image.drawing=on
	background.drawing=on
	background.color=0x00000000
	background.image.corner_radius=6
	background.image.border_width=1.5
	background.image.border_color=0x80FFFFFF
	background.image.padding_left=0
	background.image.padding_right=0
	padding_left=12.5
	padding_right=0
	width=23
	click_script="open -a Spotify"
	script="$PLUGIN_DIR/spotify.sh"
	updates=on
)

sketchybar --add item spotify.cover right \
	--set spotify.cover "${spotify_cover[@]}" \
	--subscribe spotify.cover spotify_change system_woke
