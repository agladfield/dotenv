package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

const (
	focusedWorkspaces         = "aerospace list-workspaces --focused"
	focusedPID                = `aerospace list-windows --focused | awk -F'|' '{gsub(/^ *| *$/, "", $2); print $1}'||0`
	sketchyBarQuery           = `sketchybar --query bar 2>/dev/null || echo '{"items": []}'`
	spacePrefix               = "space."
	bracketSpacePrefix        = "bracket.space."
	aeroMonitors              = `aerospace list-monitors | awk -F'|' '{print $1}'`
	aeroWorkspacesForMonitors = `aerospace list-workspaces --monitor %s --empty no`
	aeroWorkspaceWindows      = `aerospace list-windows --workspace %s | awk -F'|' '{gsub(/^ *| *$/, "", $1); print $1 $2}'`
)

func captureShell(cmd string) (*string, error) {
	execCmd := exec.Command("/bin/bash", "-c", cmd)
	lines, err := execCmd.Output()
	if err != nil {
		return nil, errors.Join(err, fmt.Errorf("%q", string(lines)))
	}

	lined := string(lines)
	lined = strings.TrimSpace(lined)
	return &lined, nil
}

func getAeroWorkspace(space string, focused int32) (*aeroWorkspace, error) {
	sessionCmd := fmt.Sprintf(aeroWorkspaceWindows, space)
	res, resErr := captureShell(sessionCmd)
	if resErr != nil {
		return nil, resErr
	}

	pairs := strings.Split(*res, "\n")

	windows := []*aeroWindow{}

	for _, pair := range pairs {
		firstSpaceIdx := strings.Index(pair, " ")
		if firstSpaceIdx == -1 {
			fmt.Println("error here", pair)
			continue
		}
		pidStr := pair[:firstSpaceIdx]
		pid64, pidErr := strconv.ParseInt(pidStr, 0, 32)
		if pidErr != nil {
			return nil, pidErr
		}
		pid := int32(pid64)
		name := strings.TrimSpace(pair[firstSpaceIdx+1:])

		windows = append(windows, &aeroWindow{
			pid:     pid,
			name:    name,
			focused: pid == focused,
		})
	}

	return &aeroWorkspace{
		space:   space,
		windows: windows,
	}, nil
}

type aeroWorkspace struct {
	space   string
	windows []*aeroWindow
}

type aeroWindow struct {
	pid     int32
	name    string
	focused bool
}

func getAllNonEmptyAeroSpaceIDs() ([]string, error) {
	monitorRes, monitorErrs := captureShell(aeroMonitors)
	if monitorErrs != nil {
		return nil, monitorErrs
	}

	monitors := strings.Split(*monitorRes, "\n")
	ids := []string{}
	spaceMap := map[string]bool{}

	for _, monitor := range monitors {
		spacesRes, monitorSpacesErr := captureShell(fmt.Sprintf(aeroWorkspacesForMonitors, monitor))
		if monitorSpacesErr != nil {
			return nil, monitorSpacesErr
		}

		spaceStrs := strings.Split(*spacesRes, "\n")
		for _, space := range spaceStrs {
			if _, included := spaceMap[space]; !included {
				spaceMap[space] = true
				ids = append(ids, space)
			}
		}
	}
	// sort alphabetically and then by length

	slices.Sort(ids)
	slices.SortFunc(ids, func(a string, b string) int {
		if len(a) > len(b) {
			return 1
		} else if len(a) < len(b) {
			return -1
		} else {
			return 0
		}
	})

	return ids, nil
}

func getAeroSession() (*aeroSession, error) {
	focusedSpace, focusedErr := captureShell(focusedWorkspaces)
	if focusedErr != nil {
		return nil, focusedErr
	}

	focusedPIDStr, focusedPIDErr := captureShell(focusedPID)
	if focusedPIDErr != nil {
		return nil, focusedPIDErr
	}
	var focusedPID64 int64
	if *focusedPIDStr != "" {
		var focusedPIDConvErr error
		focusedPID64, focusedPIDConvErr = strconv.ParseInt(*focusedPIDStr, 0, 32)
		if focusedPIDConvErr != nil {
			return nil, focusedPIDConvErr
		}
	} else {
		focusedPID64 = 0
	}

	focusedPID := int32(focusedPID64)

	spaceIDs, spaceIDsErr := getAllNonEmptyAeroSpaceIDs()
	if spaceIDsErr != nil {
		return nil, spaceIDsErr
	}

	workspaces := []*aeroWorkspace{}
	for _, spaceID := range spaceIDs {
		workspace, workspaceErr := getAeroWorkspace(spaceID, focusedPID)
		if workspaceErr != nil {
			return nil, workspaceErr
		}

		workspaces = append(workspaces, workspace)
	}

	return &aeroSession{
		order:        spaceIDs,
		focusedSpace: *focusedSpace,
		focusedPID:   focusedPID,
		workspaces:   workspaces,
	}, nil
}

type aeroSession struct {
	order        []string
	focusedSpace string
	focusedPID   int32
	workspaces   []*aeroWorkspace
}

func (s *aeroSession) getItemsCount() int {
	t := 0
	for sid, space := range s.workspaces {
		t++ // for space num
		for range space.windows {
			t++
		}
		if sid < len(s.workspaces)-1 {
			t++ // for spacer
		}
		t++ // bracket
	}
	return t
}

type seshSpaceShape struct {
	windows    int8
	hasNum     bool
	hasSpacer  bool
	hasBracket bool
}

type seshShape struct {
	spaces map[string]seshSpaceShape
	items  map[string]bool
}

func (s *aeroSession) getUpdateRequirements(existing *seshShape, sender string) requirements {
	// itemCountSame := len(existing) == s.getItemsCount()
	req := requirements{}
	if sender == senderAppFocus {
		req.updateApps = true
	} else if sender == senderWorkspaceChange {
		req.updateWorkspace = true
	} else if sender == senderNewWindow {
		// rebuild && rebuild order
		req.reorder = true
	} else {
		// forced or other
		return requirements{
			updateWorkspace: true,
			updateApps:      true,
			reorder:         true,
		}
	}

	return req
}

func (s *aeroSession) isQuickEligible(existing *seshShape, sender string) bool {
	if sender == senderNewWindow {
		return false
	}
	return len(existing.items) == s.getItemsCount()
}

type sketchQueryShape struct {
	Items []string `json:"items"`
}

type item struct {
	id           string
	width        float32
	paddingLeft  float32
	paddingRight float32
	clickScript  string

	label             string
	labelDrawing      bool
	labelPaddingLeft  float32
	labelPaddingRight float32

	backgroundDrawing    bool
	backgroundImage      string
	backgroundImageScale float32

	iconDrawing bool
}

func (i *item) toAddArgs() []string {
	return []string{"--add", "item", i.id, "left"}
}

func (i *item) toSetArgs() []string {
	setArgs := []string{
		"--set",
		i.id,
		"drawing=on",
	}
	if i.width != 0 {
		setArgs = append(setArgs, fmt.Sprintf("width=%f", i.width))
	}

	if i.paddingLeft != 0 {
		setArgs = append(setArgs, fmt.Sprintf("padding_left=%f", i.paddingLeft))
	}
	if i.paddingRight != 0 {
		setArgs = append(setArgs, fmt.Sprintf("padding_right=%f", i.paddingRight))
	}

	if i.labelDrawing {
		setArgs = append(setArgs, "label.drawing=on")
		setArgs = append(setArgs, fmt.Sprintf("label=%s", i.label))
	} else {
		setArgs = append(setArgs, "label.drawing=off")
	}

	if i.labelPaddingLeft != 0 {
		setArgs = append(setArgs, fmt.Sprintf("label.padding_left=%f", i.labelPaddingLeft))
	}
	if i.labelPaddingRight != 0 {
		setArgs = append(setArgs, fmt.Sprintf("label.padding_right=%f", i.labelPaddingRight))
	}

	if i.backgroundDrawing {
		setArgs = append(setArgs, "background.drawing=on")
	} else {
		setArgs = append(setArgs, "background.drawing=off")
	}

	if i.backgroundImage != "" {
		setArgs = append(setArgs, fmt.Sprintf("background.image=%s", i.backgroundImage))
	}
	if i.backgroundImageScale != 0 {
		setArgs = append(setArgs, fmt.Sprintf("background.image.scale=%f", i.backgroundImageScale))
	}

	if i.clickScript != "" {
		setArgs = append(setArgs, fmt.Sprintf(`click_script=%s`, i.clickScript))
	}

	return setArgs
}

type bracket struct {
	id                    string
	children              []string
	backgroundColor       string
	cornerRadius          float32
	paddingLeft           float32
	paddingRight          float32
	borderWidth           float32
	backgroundBorderColor string
	backgroundHeight      float32
	blurRadius            float32
}

func (b *bracket) toAddArgs() []string {
	addArgs := []string{"--add", "bracket", b.id}
	for _, c := range b.children {
		addArgs = append(addArgs, c)
	}

	return addArgs
}

func (b *bracket) toSetArgs() []string {
	setArgs := []string{
		"--set", b.id,
		"drawing=on",
		fmt.Sprintf("background.color=%s", b.backgroundColor),
		fmt.Sprintf("background.corner_radius=%f", b.cornerRadius),
		fmt.Sprintf("background.padding_right=%f", b.paddingRight),
		fmt.Sprintf("background.border_width=%f", b.borderWidth),
		fmt.Sprintf("background.border_color=%s", b.backgroundBorderColor),
		fmt.Sprintf("background.height=%f", b.backgroundHeight),
		fmt.Sprintf("blur_radius=%f", b.blurRadius),
	}

	return setArgs
}

func (b *bracket) removeArgs() []string {
	return []string{"--remove", b.id}
}

func getExistingItems(sketchQ string) (*seshShape, error) {
	output := sketchQueryShape{}
	unmarshErr := json.Unmarshal([]byte(sketchQ), &output)
	if unmarshErr != nil {
		return nil, unmarshErr
	}

	itemMap := map[string]bool{}
	spacesMap := map[string]seshSpaceShape{}

	for _, item := range output.Items {
		if !strings.HasPrefix(item, spacePrefix) && !strings.HasPrefix(item, bracketSpacePrefix) {
			continue
		}
		itemMap[item] = true
		if strings.HasPrefix(item, bracketSpacePrefix) {
			spaceID := strings.TrimPrefix(item, bracketSpacePrefix)
			// fmt.Println(spaceID)
			// spaceSeshRecord, existSeshSpace := existSesh.spaces[""]
			existSpace := spacesMap[spaceID]
			existSpace.hasBracket = true
			spacesMap[spaceID] = existSpace
		} else {
			spaceID1stHalf := strings.TrimPrefix(item, spacePrefix)
			spaceIDTrashIdx := strings.Index(spaceID1stHalf, ".")
			if spaceIDTrashIdx == -1 {
				// error
				fmt.Println("error here should not be reachable")
				continue
			}
			spaceID := spaceID1stHalf[:spaceIDTrashIdx]
			// fmt.Println(spaceID)
			existSpace := spacesMap[spaceID]
			// if !spaceExists {
			// 	spacesMap[spaceID] = seshSpaceShape{}
			// }

			// space item
			if strings.Contains(item, ".app") {
				existSpace.windows++
			} else if strings.Contains(item, ".num") {
				existSpace.hasNum = true
			} else {
				existSpace.hasSpacer = true
			}
			spacesMap[spaceID] = existSpace
		}
	}

	existSesh := seshShape{
		spaces: spacesMap,
		items:  itemMap,
	}

	// fmt.Println(itemMap)

	return &existSesh, nil
}

func getSketchyBarItems() (*seshShape, error) {
	sketch, sketchErr := captureShell(sketchyBarQuery)
	if sketchErr != nil {
		return nil, sketchErr
	}

	return getExistingItems(*sketch)
}

type requirements struct {
	updateWorkspace bool // workspace change
	updateApps      bool // focus
	reorder         bool
}

func (s *aeroSession) calculate(existing seshShape, req requirements) []string {
	consumedSpaces := map[string]bool{}
	args := []string{}
	var needsReOrder = false
	if len(existing.spaces) < len(s.workspaces) {
		needsReOrder = true
	}
	// check for deletion
	newestOrder := seshShape{
		spaces: map[string]seshSpaceShape{},
	}
	for sid, space := range s.workspaces {
		newestShape := seshSpaceShape{}
		spaceScript := fmt.Sprintf("aerospace workspace %s", space.space)
		// number item
		spaceArgs := []string{}

		var spaceBracketNeedsRebuild = false
		existSpace := existing.spaces[space.space]
		if len(space.windows) != int(existSpace.windows) {
			spaceBracketNeedsRebuild = true
			if len(space.windows) < int(existSpace.windows) {
				// shortened
				for i := range existSpace.windows {
					if int(i) > (len(space.windows) - 1) {
						windowItemID := fmt.Sprintf("space.%s.app%d", space.space, i)
						spaceArgs = append(spaceArgs, "--remove", windowItemID)
					}
				}
			} else {
				// lengthened
				needsReOrder = true
			}
		}

		numItemID := fmt.Sprintf("space.%s.num", space.space)
		numItem := item{
			id:                numItemID,
			label:             fmt.Sprint(space.space),
			paddingLeft:       2.5,
			labelDrawing:      true,
			iconDrawing:       false,
			clickScript:       spaceScript,
			backgroundDrawing: false,
		}
		if _, numExists := existing.items[numItemID]; !numExists {
			spaceArgs = append(spaceArgs, numItem.toAddArgs()...)
			spaceArgs = append(spaceArgs, numItem.toSetArgs()...)
		}
		newestShape.hasNum = true

		spaceChildren := []string{numItemID}
		if req.updateApps || spaceBracketNeedsRebuild {
			for i, window := range space.windows {
				windowItemID := fmt.Sprintf("space.%s.app%d", space.space, i)
				spaceChildren = append(spaceChildren, windowItemID)
				var paddingRight float32 = 1.5
				if i == len(space.windows)-1 {
					paddingRight = 10.0
				}
				windowItem := item{
					id:                   windowItemID,
					backgroundDrawing:    true,
					backgroundImageScale: 0.6,
					paddingLeft:          1.5,
					paddingRight:         paddingRight,
					backgroundImage:      fmt.Sprintf("app.%s", window.name),
					label:                window.name,
					labelDrawing:         window.focused,
					labelPaddingLeft:     20,
					labelPaddingRight:    10,
					clickScript:          spaceScript,
				}
				if _, windowExists := existing.items[windowItemID]; !windowExists {
					spaceArgs = append(spaceArgs, windowItem.toAddArgs()...)
				}
				spaceArgs = append(spaceArgs, windowItem.toSetArgs()...)
				// if not exist do add
				// otherwise do set only
			}
		}
		newestShape.windows = int8(len(space.windows))

		if sid < len(s.workspaces)-1 {
			spacerItemID := fmt.Sprintf("space.%s.spacer", space.space)
			spacerItem := item{
				id:    spacerItemID,
				width: 5,
			}
			if _, spacerExists := existing.items[spacerItemID]; !spacerExists {
				spaceArgs = append(spaceArgs, spacerItem.toAddArgs()...)
				spaceArgs = append(spaceArgs, spacerItem.toSetArgs()...)
			}
			newestShape.hasSpacer = true
		}

		if req.updateWorkspace || spaceBracketNeedsRebuild {
			bracketColor := "0x40ffffff"
			if space.space == s.focusedSpace {
				bracketColor = "0x88ffffff"
			}

			// bracket
			spaceBracketID := fmt.Sprintf("bracket.space.%s", space.space)
			spaceBracket := bracket{
				id:                    spaceBracketID,
				children:              spaceChildren,
				backgroundColor:       bracketColor,
				cornerRadius:          20,
				paddingRight:          20,
				borderWidth:           2,
				backgroundHeight:      30,
				blurRadius:            4,
				backgroundBorderColor: "0x30FFFFFF",
			}

			if spaceBracketNeedsRebuild {
				spaceArgs = append(spaceArgs, spaceBracket.removeArgs()...)
			}

			if _, bracketExists := existing.items[spaceBracketID]; !bracketExists || spaceBracketNeedsRebuild {
				spaceArgs = append(spaceArgs, spaceBracket.toAddArgs()...)
				// spaceArgs = append(spaceArgs, spaceBracket.toSetArgs()...)
			}
			// spaceArgs = append(spaceArgs, spaceBracket.toAddArgs()...)
			spaceArgs = append(spaceArgs, spaceBracket.toSetArgs()...)
		}
		newestShape.hasBracket = true
		newestOrder.spaces[space.space] = newestShape
		consumedSpaces[space.space] = true

		args = append(args, spaceArgs...)
	}

	for es, spaceData := range existing.spaces {
		if _, consumed := consumedSpaces[es]; !consumed {
			eraseArgs := []string{}
			// remove bracket and items
			if spaceData.hasBracket {
				eraseArgs = append(eraseArgs, "--remove", fmt.Sprintf("bracket.space.%s", es))
			}
			if spaceData.hasNum {
				eraseArgs = append(eraseArgs, "--remove", fmt.Sprintf("space.%s.num", es))
			}
			if spaceData.hasSpacer {
				eraseArgs = append(eraseArgs, "--remove", fmt.Sprintf("space.%s.spacer", es))
			}
			for i := range spaceData.windows {
				eraseArgs = append(eraseArgs, "--remove", fmt.Sprintf("space.%s.app%d", es, i))
			}
			// eraseArgs = append(eraseArgs, "--remove", fmt.Sprintf("bracket.space.%s", es))
			args = append(args, eraseArgs...)
		}
	}

	if needsReOrder {
		reorderArgs := []string{"--reorder"}
		for _, oS := range s.order {
			newShape, exists := newestOrder.spaces[oS]
			if !exists {
				// should never reach here
				continue
			}
			// num
			if newShape.hasNum {
				reorderArgs = append(reorderArgs, fmt.Sprintf("space.%s.num", oS))
			}
			// apps
			for i := range newShape.windows {
				reorderArgs = append(reorderArgs, fmt.Sprintf("space.%s.app%d", oS, i))
			}
			// spacer if has spacer
			if newShape.hasSpacer {
				reorderArgs = append(reorderArgs, fmt.Sprintf("space.%s.spacer", oS))
			}
			// bracket
			if newShape.hasBracket {
				reorderArgs = append(reorderArgs, fmt.Sprintf("bracket.space.%s", oS))
			}
		}
		args = append(args, reorderArgs...)
	}

	return args
}

const (
	// When the focused window is changed
	senderAppFocus = "aerospace_focus_change"
	// When a new window is created
	senderNewWindow = "aerospace_window_change"
	// When the workspace number is changed
	senderWorkspaceChange = "aerospace_workspace_change"
)

// brackets don't all need to be rebuilt when a window is added/closed,
// just the target bracket

func program() error {
	session, sessionErr := getAeroSession()
	if sessionErr != nil {
		return sessionErr
	}

	existing, existErr := getSketchyBarItems()
	if existErr != nil {
		return existErr
	}

	sender := os.Getenv("SENDER")
	fmt.Println(sender)
	updateRequirements := session.getUpdateRequirements(existing, sender)

	commands := session.calculate(*existing, updateRequirements)
	return exec.Command("sketchybar", commands...).Run()
}

func main() {
	// dur := time.Now()
	err := program()
	if err != nil {
		log.Fatalln(err)
	}
	// fmt.Println(time.Since(dur))
	os.Exit(0)
}

// TODO:
// When it comes to deletion, we should be checking if we are deleting:
//// A Whole bracket (and spacer)
//// Just a window item
//// Multiple window items
// When it comes to reordering:
//// on window additions is when we should trigger reorder
// When a new window is created:
//// Bracket has to be destroyed and rebuilt -> trigger reorder
// Optimize SET args by creating pre-determined choices between FOCUSED/UNFOCUSED
