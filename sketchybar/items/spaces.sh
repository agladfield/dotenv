#!/bin/bash

sketchybar --add event aerospace_workspace_change --add event aerospace_window_change --add event aerospace_focus_change

sketchybar --add item spaces.manager left \
  --subscribe spaces.manager aerospace_workspace_change aerospace_window_change aerospace_focus_change \
  --set spaces.manager \
  script="FOCUSED_WORKSPACE=$FOCUSED_WORKSPACE PREV_WORKSPACE=$PREV_WORKSPACE $HELPER_DIR/aerosesh/bin/aerosesh" \
  updates=on \
  drawing=off
