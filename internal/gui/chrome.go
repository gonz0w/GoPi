package gui

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"time"

	uilayout "forge/internal/layout"
	"forge/internal/session"
	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

var spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (a *App) activityFrame() string {
	if a.theme.Motion.Mode != "full" {
		return "•"
	}
	return spinFrames[a.spin%len(spinFrames)]
}

func (a *App) layoutHeader(gtx layout.Context, n uilayout.Node) layout.Dimensions {
	if n.Height > 0 {
		h := gtx.Dp(unit.Dp(n.Height))
		gtx.Constraints.Min.Y = h
		gtx.Constraints.Max.Y = h
	}
	a.fill(gtx, a.pal.Header)
	st := a.rt.ConnectionStatus()
	modelName := "no model"
	modelCol := a.pal.Danger
	if st.Model != "" {
		modelName = st.Model
		modelCol = a.pal.Accent
	} else if a.sess != nil && a.sess.Model != "" && a.sess.Model != "default" {
		modelName = a.sess.Model
		modelCol = a.pal.Accent
	}
	if a.busy {
		modelName = a.activityFrame() + "  " + a.status
		modelCol = a.pal.Accent
	}
	if a.layoutBtn.Clicked(gtx) {
		a.startLayoutPick()
	}
	if a.themeBtn.Clicked(gtx) {
		a.startThemePick()
	}
	if a.modelBtn.Clicked(gtx) {
		a.command("/model")
	}
	if a.inspectBtn.Clicked(gtx) {
		a.openInspector(inspectorActivity)
		if a.compact(gtx) {
			a.showInspectorOverlay()
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 15, a.pal.Fg, "FORGE", font.Bold, 1)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if gtx.Constraints.Max.X < gtx.Dp(420) {
							return layout.Dimensions{}
						}
						return a.label(gtx, 12, a.pal.Muted, "local agents · you stay in the loop", font.Normal, 1)
					}),
					layout.Flexed(1, layout.Spacer{}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &a.inspectBtn, btnGhost, "Inspect", a.pal.Header, a.pal.Accent)
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &a.layoutBtn, btnGhost, "Layout · "+a.lay.Title(), a.pal.Header, color.NRGBA{})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						name := a.theme.Name
						if name == "" {
							name = a.theme.ID
						}
						return a.button(gtx, &a.themeBtn, btnGhost, "Theme · "+name, a.pal.Header, color.NRGBA{})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, &a.modelBtn, btnGhost, modelName, a.pal.Header, modelCol)
					}),
				)
			})
		}),
		layout.Rigid(a.hLine),
	)
}

func (a *App) layoutSidebar(gtx layout.Context, n uilayout.Node) layout.Dimensions {
	a.fill(gtx, a.pal.Sidebar)
	if a.newBtn.Clicked(gtx) {
		a.command("/new")
	}
	if a.searchBtn.Clicked(gtx) {
		a.sessionSearch = !a.sessionSearch
		if a.sessionSearch {
			a.requestFocus(focusSessionSearch)
		} else {
			a.sessionEd.SetText("")
			a.requestFocus(focusComposer)
		}
	}
	visible := a.visibleSessions()
	a.ensureClicks(&a.sessClicks, len(visible))
	a.ensureClicks(&a.sessActions, len(visible))
	for i := range visible {
		if i < len(a.sessClicks) && a.sessClicks[i].Clicked(gtx) {
			a.loadSessionID(visible[i].ID)
		}
		if i < len(a.sessActions) && a.sessActions[i].Clicked(gtx) {
			a.openSessionActions(visible[i].ID)
		}
	}
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(14), Left: unit.Dp(12), Right: unit.Dp(12), Bottom: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 11, a.pal.Muted, "SESSIONS", font.Medium, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								label := "Search"
								if a.sessionSearch {
									label = "Close"
								}
								return a.button(gtx, &a.searchBtn, btnGhost, label, a.pal.Sidebar, color.NRGBA{})
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.button(gtx, &a.newBtn, btnSoft, "+ New", a.pal.Sidebar, color.NRGBA{})
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !a.sessionSearch {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Bottom: unit.Dp(10)}.Layout(gtx, a.sessionSearchBox)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					if len(visible) == 0 {
						return layout.Inset{Left: unit.Dp(14), Right: unit.Dp(14)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							text := "No sessions yet"
							if len(a.sessions) > 0 {
								text = "No matching sessions"
							}
							return a.label(gtx, 12, a.pal.Muted, text, font.Normal, 2)
						})
					}
					return material.List(a.th, &a.sessList).Layout(gtx, len(visible), func(gtx layout.Context, i int) layout.Dimensions {
						return a.sessionRow(gtx, visible[i], i)
					})
				}),
			)
		}),
		layout.Rigid(a.vLine),
	)
}

func (a *App) sessionSearchBox(gtx layout.Context) layout.Dimensions {
	gtx.Constraints.Min.Y = gtx.Dp(34)
	macro := op.Record(gtx.Ops)
	ed := material.Editor(a.th, &a.sessionEd, "Filter sessions")
	ed.TextSize = 12
	ed.Color = a.pal.Fg
	ed.HintColor = a.pal.Muted
	ed.SelectionColor = mix(a.pal.Accent, a.pal.Sidebar, 0.6)
	dims := layout.Inset{Left: unit.Dp(9), Right: unit.Dp(9), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(gtx, ed.Layout)
	call := macro.Stop()
	rr := gtx.Dp(8)
	border := mix(a.pal.Sidebar, a.pal.Fg, 0.16)
	if gtx.Focused(&a.sessionEd) {
		border = mix(a.pal.Accent, a.pal.Sidebar, 0.3)
	}
	paint.FillShape(gtx.Ops, border, clip.RRect{Rect: image.Rectangle{Max: dims.Size}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
	inset := gtx.Dp(1)
	inner := image.Rectangle{Min: image.Pt(inset, inset), Max: image.Pt(dims.Size.X-inset, dims.Size.Y-inset)}
	paint.FillShape(gtx.Ops, a.pal.Sidebar, clip.RRect{Rect: inner, NE: rr - inset, NW: rr - inset, SE: rr - inset, SW: rr - inset}.Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
}

func (a *App) sessionRow(gtx layout.Context, s *session.Session, i int) layout.Dimensions {
	title := clipRunes(sessionTitle(s), 42)
	when := s.UpdatedAt.Local().Format("Jan 2  15:04")
	if s.UpdatedAt.IsZero() {
		when = s.CreatedAt.Local().Format("Jan 2  15:04")
	}
	active := a.sess != nil && s.ID == a.sess.ID
	return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		macro := op.Record(gtx.Ops)
		dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return a.sessClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								col := a.pal.Fg
								w := font.Normal
								if active {
									col = a.pal.OnSelected
									w = font.Medium
								}
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										if s.PinnedAt == nil {
											return layout.Dimensions{}
										}
										return layout.Inset{Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return a.label(gtx, 10, col, "•", font.Normal, 1)
										})
									}),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return a.label(gtx, 13, col, title, w, 1)
									}),
								)
							}),
							layout.Rigid(layout.Spacer{Height: unit.Dp(2)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								col := a.pal.Muted
								if active {
									col = mix(a.pal.OnSelected, a.pal.Selected, 0.4)
								}
								return a.label(gtx, 11, col, when+"  "+s.Agent, font.Normal, 1)
							}),
						)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				tint := a.pal.Muted
				if active {
					tint = mix(a.pal.OnSelected, a.pal.Selected, 0.35)
				}
				return layout.Inset{Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return a.iconButton(gtx, &a.sessActions[i], iconMoreVertical, tint)
				})
			}),
		)
		call := macro.Stop()
		bg := a.pal.Sidebar
		if active {
			bg = a.pal.Selected
		} else if a.sessClicks[i].Hovered() || a.sessActions[i].Hovered() {
			bg = mix(a.pal.Sidebar, a.pal.Fg, 0.08)
		}
		rr := gtx.Dp(8)
		paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}
	})
}

func (a *App) layoutConversation(gtx layout.Context) layout.Dimensions {
	if !a.hasChat() && !a.busy {
		return a.layoutWelcome(gtx)
	}
	if a.latestBtn.Clicked(gtx) {
		a.chatList.ScrollToEnd = true
		a.chatList.Position.BeforeEnd = false
		a.newOutput = false
	}
	padding := a.lay.Conversation.Padding
	if padding <= 0 {
		padding = 20
	}
	return layout.Inset{Left: unit.Dp(padding), Right: unit.Dp(padding), Top: unit.Dp(12), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		maxWidth := gtx.Dp(unit.Dp(a.lay.Conversation.MaxWidth))
		if maxWidth <= 0 || maxWidth > gtx.Constraints.Max.X {
			maxWidth = gtx.Constraints.Max.X
		}
		side := (gtx.Constraints.Max.X - maxWidth) / 2
		return layout.Inset{Left: unit.Dp(float32(side) / gtx.Metric.PxPerDp), Right: unit.Dp(float32(side) / gtx.Metric.PxPerDp)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			indices := a.conversationBlockIndices()
			itemCount := len(indices)
			if a.busy {
				itemCount++
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return material.List(a.th, &a.chatList).Layout(gtx, itemCount, func(gtx layout.Context, i int) layout.Dimensions {
						if i == len(indices) {
							return a.layoutActivityRow(gtx)
						}
						section := &a.blocks[indices[i]]
						if isBufferedModelBlock(*section) {
							return layout.Dimensions{}
						}
						return a.layoutBlock(gtx, section, i == itemCount-1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !a.newOutput {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return a.button(gtx, &a.latestBtn, btnSoft, "Jump to latest", a.pal.Bg, a.pal.Accent)
						})
					})
				}),
			)
		})
	})
}

func (a *App) layoutActivityRow(gtx layout.Context) layout.Dimensions {
	label := "Working"
	if a.cancelling {
		label = "Stopping agent"
	}
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 13, a.pal.Accent, a.activityFrame(), font.Medium, 1)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(9)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, a.pal.Fg, label, font.Medium, 1)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 11, a.pal.Muted, a.status, font.Normal, 1)
			}),
		)
	})
	call := macro.Stop()
	radius := a.theme.Semantic.Radii.Small
	if radius <= 0 {
		radius = 6
	}
	a.paintSurface(gtx, dims.Size, mix(a.pal.Card, a.pal.Accent, 0.06), mix(a.pal.Card, a.pal.Accent, 0.18), unit.Dp(radius))
	call.Add(gtx.Ops)
	return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(layout.Context) layout.Dimensions { return dims })
}

func (a *App) layoutBlock(gtx layout.Context, bl *block, last bool) layout.Dimensions {
	progress := a.motionProgress(gtx, bl.AppearedAt, false)
	offset := op.Offset(image.Pt(0, int(float32(gtx.Dp(4))*(1-progress)))).Push(gtx.Ops)
	defer offset.Pop()
	opacity := paint.PushOpacity(gtx.Ops, progress)
	defer opacity.Pop()
	visual := a.visualFor(bl.Kind)
	fg := visual.FG
	bot := unit.Dp(a.lay.Conversation.MessageGap)
	if bot <= 0 {
		bot = unit.Dp(14)
	}
	if last {
		bot = unit.Dp(4)
	}
	copyClick := a.blockControl(a.blockCopy, bl.ID)
	toggleClick := a.blockControl(a.blockToggle, bl.ID)
	if copyClick.Clicked(gtx) {
		a.copyText(bl.Text)
	}
	if toggleClick.Clicked(gtx) {
		bl.Collapsed = !bl.Collapsed
		bl.CollapseSet = true
		bl.ChangedAt = gtx.Now
	}
	return layout.Inset{Bottom: bot}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		inset := layout.Inset{Top: unit.Dp(9), Bottom: unit.Dp(9), Left: unit.Dp(11), Right: unit.Dp(11)}
		background, surfaceBorder := visual.BG, visual.Border
		macro := op.Record(gtx.Ops)
		dims := inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return a.layoutBlockHeader(gtx, bl, visual, copyClick)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if bl.Text == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						contentOpacity := paint.PushOpacity(gtx.Ops, a.motionProgress(gtx, bl.ChangedAt, false))
						defer contentOpacity.Pop()
						if bl.Collapsed {
							return a.plainTranscriptText(gtx, bl.ID+":preview", previewText(bl.Text, a.lay.Conversation.PreviewLines), fg, bl.Kind == "thinking")
						}
						if (bl.Kind == "assistant" || bl.Kind == "workflow") && bl.Completed {
							return a.layoutMarkdown(gtx, bl, fg)
						}
						return a.plainTranscriptText(gtx, bl.ID+":body", bl.Text, fg, bl.Kind == "thinking")
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lineCount := transcriptLineCount(bl.Text)
					collapsible := bl.Collapsed || bl.CollapseSet
					threshold := collapseLineThreshold(a.lay.Conversation, bl.Kind)
					collapsible = collapsible || threshold > 0 && lineCount >= threshold
					if !collapsible {
						return layout.Dimensions{}
					}
					label := fmt.Sprintf("Show more · %d lines", transcriptLineCount(bl.Text))
					if !bl.Collapsed {
						label = fmt.Sprintf("Show less · %d lines", lineCount)
					}
					return layout.Inset{Top: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, toggleClick, btnGhost, label, background, a.pal.Muted)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if bl.Kind != "assistant" || bl.RunID == "" {
						return layout.Dimensions{}
					}
					return a.layoutTurnActivityLink(gtx, bl)
				}),
			)
		})
		call := macro.Stop()
		if background.A > 0 {
			radius := a.theme.Semantic.Radii.Small
			if radius <= 0 {
				radius = 6
			}
			a.paintSurface(gtx, dims.Size, background, surfaceBorder, unit.Dp(radius))
		}
		call.Add(gtx.Ops)
		return dims
	})
}

func (a *App) blockControl(controls map[string]*widget.Clickable, id string) *widget.Clickable {
	control := controls[id]
	if control == nil {
		control = new(widget.Clickable)
		controls[id] = control
	}
	return control
}

func (a *App) layoutBlockHeader(gtx layout.Context, bl *block, visual contentVisual, copyClick *widget.Clickable) layout.Dimensions {
	title := map[string]string{"user": "You", "assistant": "Assistant", "thinking": "Reasoning", "tool": "Tool", "workflow": "Workflow"}[bl.Kind]
	if title == "" {
		title = bl.Kind
	}
	if bl.Title != "" {
		title = bl.Title
	} else if visual.Prefix != "" {
		title = visual.Prefix
	}
	status := bl.Status
	if bl.Duration > 0 {
		status += " · " + bl.Duration.Round(time.Millisecond).String()
	}
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 11, visual.Accent, title, font.Medium, 1)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return a.label(gtx, 10, a.pal.Muted, status, font.Normal, 1)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if bl.Text == "" {
				return layout.Dimensions{}
			}
			return a.iconButton(gtx, copyClick, iconCopy, a.pal.Muted)
		}),
	)
}

func (a *App) plainTranscriptText(gtx layout.Context, key, text string, fg color.NRGBA, italic bool) layout.Dimensions {
	label := material.Body1(a.th, text)
	label.Color = fg
	label.TextSize = 14
	if italic {
		label.Font.Style = font.Italic
	}
	return a.layoutSelectableLabel(gtx, key, label)
}

func (a *App) layoutMarkdown(gtx layout.Context, bl *block, bodyFG color.NRGBA) layout.Dimensions {
	parts := parseMarkdown(bl.Text)
	codeIndex := 0
	children := make([]layout.FlexChild, 0, len(parts))
	for partIndex, part := range parts {
		partIndex := partIndex
		part := part
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if part.Kind == "code" {
				idx := codeIndex
				codeIndex++
				return a.layoutCodeBlock(gtx, bl.ID, idx, part)
			}
			size, weight := unit.Sp(14), font.Normal
			inset := layout.Inset{Bottom: unit.Dp(7)}
			if part.Kind == "heading" {
				size, weight = unit.Sp(18), font.Medium
				if part.Level > 2 {
					size = 16
				}
				inset.Top = unit.Dp(5)
			}
			return inset.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(a.th, part.Text)
				label.Color, label.TextSize, label.Font.Weight = bodyFG, size, weight
				if part.Kind == "quote" {
					label.Color = a.pal.Secondary
					label.Font.Style = font.Italic
				}
				return a.layoutSelectableLabel(gtx, fmt.Sprintf("%s:markdown:%d", bl.ID, partIndex), label)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (a *App) layoutCodeBlock(gtx layout.Context, blockID string, index int, part markdownPart) layout.Dimensions {
	controls := a.codeCopy[blockID]
	for len(controls) <= index {
		controls = append(controls, new(widget.Clickable))
	}
	a.codeCopy[blockID] = controls
	control := a.codeCopy[blockID][index]
	if control.Clicked(gtx) {
		a.copyText(part.Text)
	}
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(9), Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, 10, a.pal.Muted, part.Language, font.Normal, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return a.button(gtx, control, btnGhost, "Copy code", a.pal.Card, a.pal.Muted)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				label := material.Body1(a.th, part.Text)
				label.Color, label.TextSize = a.pal.CodeFG, 13
				label.Font.Typeface = "Go Mono"
				return a.layoutSelectableLabel(gtx, fmt.Sprintf("%s:code:%d", blockID, index), label)
			}),
		)
	})
	call := macro.Stop()
	radius := a.theme.Semantic.Radii.Medium
	if radius <= 0 {
		radius = 8
	}
	a.paintSurface(gtx, dims.Size, a.pal.CodeBG, a.pal.CodeBorder, unit.Dp(radius))
	call.Add(gtx.Ops)
	return dims
}

func (a *App) layoutWelcome(gtx layout.Context) layout.Dimensions {
	st := a.rt.ConnectionStatus()
	inited := a.ui.initialized
	type step struct {
		ok       bool
		cmd, why string
	}
	steps := []step{
		{st.Model != "", "/connect", "attach a model"},
		{inited, "/init", "this folder becomes a project"},
		{false, "/help", "the map"},
		{false, "/tools", "what to install"},
	}
	for _, l := range a.launchItems() {
		hint := l.Hint
		if hint == "" {
			hint = "pack command"
		}
		steps = append(steps, step{false, l.Slash, hint})
	}
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = gtx.Dp(520)
		if gtx.Constraints.Max.X > gtx.Constraints.Min.X && gtx.Constraints.Min.X > 0 {
			// keep
		}
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Top: unit.Dp(22), Bottom: unit.Dp(22), Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			var children []layout.FlexChild
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 18, a.pal.Accent, "A thin harness. Small models. Real tools.", font.Medium, 2)
			}))
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(8)}.Layout))
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 13, a.pal.Muted, "You drive. Tests decide. Packs are optional.", font.Normal, 2)
			}))
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(18)}.Layout))
			for _, s := range steps {
				s := s
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					mark, mcol := "○", a.pal.Muted
					if s.ok {
						mark, mcol = "●", a.pal.Accent
					}
					return layout.Inset{Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 13, mcol, mark, font.Normal, 1)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 13, a.pal.Accent, s.cmd, font.Medium, 1)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 13, a.pal.Muted, s.why, font.Normal, 1)
							}),
						)
					})
				}))
			}
			children = append(children, layout.Rigid(layout.Spacer{Height: unit.Dp(10)}.Layout))
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 12, a.pal.Muted, "Type to chat · Enter sends · Shift+Enter for a newline · ↑ history when the box is empty · Esc closes dialogs", font.Normal, 2)
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
		call := macro.Stop()
		rr := gtx.Dp(14)
		bg := a.pal.Card
		paint.FillShape(gtx.Ops, bg, clip.RRect{Rect: image.Rectangle{Max: dims.Size}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
		call.Add(gtx.Ops)
		return dims
	})
}

func (a *App) layoutSelectableLabel(gtx layout.Context, key string, label material.LabelStyle) layout.Dimensions {
	if a.textSelect == nil {
		a.textSelect = map[string]*widget.Selectable{}
	}
	state := a.textSelect[key]
	if state == nil {
		state = new(widget.Selectable)
		a.textSelect[key] = state
	}
	label.State = state
	label.SelectionColor = mix(a.pal.Accent, a.pal.Bg, 0.6)
	dims := label.Layout(gtx)
	a.copySelection(key, state.SelectedText())
	return dims
}

func (a *App) layoutComposer(gtx layout.Context, n uilayout.Node) layout.Dimensions {
	if n.Height > 0 {
		h := gtx.Dp(unit.Dp(n.Height))
		gtx.Constraints.Min.Y = h
		gtx.Constraints.Max.Y = h
	}
	for {
		ev, ok := a.editor.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok && a.overlay == overlayNone {
			if !a.handleSlashKey(key.NameEnter) {
				a.submitEditor()
			}
		}
	}
	if text := a.editor.Text(); text != a.slashText {
		a.slashText = text
		a.slashDismissed = false
		a.slashIdx = 0
	}
	if a.sendBtn.Clicked(gtx) && a.overlay == overlayNone {
		if a.busy {
			a.cancelRun()
		} else {
			a.submitEditor()
		}
	}
	var hints []string
	for _, spec := range a.commandCatalog() {
		if spec.Hint || spec.Slash == "/init" && !a.ui.initialized {
			hints = append(hints, spec.Slash)
		}
	}
	hint := strings.Join(hints, "  ")
	if a.busy {
		hint = "/cancel or the Stop button interrupts the run"
	}
	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.hLine),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(16), Right: unit.Dp(16), Top: unit.Dp(10), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, a.composerBox),
					layout.Rigid(layout.Spacer{Width: unit.Dp(12)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if a.busy {
							label := a.activityFrame() + "  Stop"
							if a.cancelling {
								label = "Stopping..."
							}
							return a.button(gtx, &a.sendBtn, btnPrimary, label, a.pal.Bg, a.pal.Danger)
						}
						return a.button(gtx, &a.sendBtn, btnPrimary, "Send", a.pal.Bg, color.NRGBA{})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(16), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return a.label(gtx, 11, a.pal.Muted, hint, font.Normal, 1)
			})
		}),
	)
	a.layoutSlashSuggestions(gtx)
	return dims
}

func (a *App) layoutSlashSuggestions(gtx layout.Context) {
	items := a.slashSuggestions()
	if len(items) == 0 {
		return
	}
	if a.slashIdx >= len(items) {
		a.slashIdx = len(items) - 1
	}
	a.ensureClicks(&a.slashClicks, len(items))
	for i := range items {
		if a.slashClicks[i].Clicked(gtx) {
			a.insertCommand(items[i])
			return
		}
	}
	rowH := gtx.Dp(36)
	h := rowH*len(items) + gtx.Dp(10)
	w := gtx.Constraints.Max.X - gtx.Dp(112)
	if w > gtx.Dp(560) {
		w = gtx.Dp(560)
	}
	if w < gtx.Dp(240) {
		w = gtx.Constraints.Max.X
	}
	stack := op.Offset(image.Pt(gtx.Dp(16), -h)).Push(gtx.Ops)
	defer stack.Pop()
	gtx.Constraints.Min = image.Pt(w, h)
	gtx.Constraints.Max = image.Pt(w, h)
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: unit.Dp(5), Bottom: unit.Dp(5), Left: unit.Dp(5), Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(items))
		for i, spec := range items {
			i, spec := i, spec
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				gtx.Constraints.Min.Y = rowH
				return a.slashClicks[i].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					bg := a.pal.Modal
					fg := a.pal.Fg
					if i == a.slashIdx {
						bg = a.pal.Selected
						fg = a.pal.OnSelected
					}
					paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, rowH)}.Op())
					return layout.Inset{Left: unit.Dp(9), Right: unit.Dp(9)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 13, fg, spec.Slash, font.Medium, 1)
							}),
							layout.Rigid(layout.Spacer{Width: unit.Dp(10)}.Layout),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return a.label(gtx, 12, fg, spec.Description, font.Normal, 1)
							}),
						)
					})
				})
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := macro.Stop()
	rr := gtx.Dp(10)
	paint.FillShape(gtx.Ops, a.pal.Modal, clip.RRect{Rect: image.Rectangle{Max: dims.Size}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
	call.Add(gtx.Ops)
}

func (a *App) composerBox(gtx layout.Context) layout.Dimensions {
	return a.fieldBox(gtx, a.pal.Composer, a.pal.Bg, gtx.Focused(&a.editor), func(gtx layout.Context) layout.Dimensions {
		ed := material.Editor(a.th, &a.editor, "Ask Forge…")
		ed.Color = a.pal.Fg
		ed.HintColor = a.pal.Muted
		ed.SelectionColor = mix(a.pal.Accent, a.pal.Bg, 0.6)
		return ed.Layout(gtx)
	})
}

// fieldBox frames a text editor: rounded fill, hairline border that turns
// accent while focused.
func (a *App) fieldBox(gtx layout.Context, fill, base color.NRGBA, focused bool, f func(gtx layout.Context) layout.Dimensions) layout.Dimensions {
	rr := gtx.Dp(12)
	gtx.Constraints.Min.Y = gtx.Dp(46)
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}.Layout(gtx, f)
	call := macro.Stop()
	size := dims.Size
	b := gtx.Dp(1)
	border := mix(base, a.pal.Fg, 0.18)
	if focused {
		border = a.pal.Focus
	}
	inner := image.Rectangle{Min: image.Pt(int(b), int(b)), Max: image.Pt(size.X-int(b), size.Y-int(b))}
	ri := rr - b
	paint.FillShape(gtx.Ops, border, clip.RRect{Rect: image.Rectangle{Max: size}, NE: rr, NW: rr, SE: rr, SW: rr}.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, fill, clip.RRect{Rect: inner, NE: ri, NW: ri, SE: ri, SW: ri}.Op(gtx.Ops))
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

func (a *App) layoutStatusBar(gtx layout.Context, n uilayout.Node) layout.Dimensions {
	if n.Height > 0 {
		h := gtx.Dp(unit.Dp(n.Height))
		gtx.Constraints.Min.Y = h
		gtx.Constraints.Max.Y = h
	}
	a.fill(gtx, a.pal.Status)
	view := resolveStatusBar(a.bar, a.vars(), a.compact(gtx))
	render := func(gtx layout.Context, items []statusText, fallback color.NRGBA) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(items)*2)
		for i, item := range items {
			if i > 0 {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return a.label(gtx, unit.Sp(view.fontSize), parseColor(a.theme.StatusBarSep.FG, a.pal.Muted), view.sep, font.Normal, 1)
					})
				}))
			}
			item := item
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				style := a.theme.Named(item.style)
				styleFallback := fallback
				switch strings.ToLower(item.style) {
				case "info", "notice_info":
					styleFallback = a.pal.Info
				case "success", "notice_success":
					styleFallback = a.pal.Success
				case "warning", "notice_warning":
					styleFallback = a.pal.Warning
				case "error", "notice_error":
					styleFallback = a.pal.Danger
				}
				weight := font.Normal
				if style.Bold {
					weight = font.Bold
				}
				return a.label(gtx, unit.Sp(view.fontSize), parseColor(style.FG, styleFallback), item.text, weight, 1)
			}))
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx, children...)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.hLine),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(view.padding), Right: unit.Dp(view.padding)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				size := gtx.Constraints.Max
				type measured struct {
					dims layout.Dimensions
					call op.CallOp
				}
				measure := func(items []statusText, fallback color.NRGBA, maxWidth int) measured {
					mgtx := gtx
					mgtx.Constraints.Min = image.Point{}
					if maxWidth >= 0 && maxWidth < mgtx.Constraints.Max.X {
						mgtx.Constraints.Max.X = maxWidth
					}
					macro := op.Record(gtx.Ops)
					dims := render(mgtx, items, fallback)
					return measured{dims: dims, call: macro.Stop()}
				}
				base := parseColor(a.theme.StatusBar.FG, a.pal.Fg)
				sideMax := max(0, (size.X-gtx.Dp(12))/2)
				left := measure(view.left, base, sideMax)
				right := measure(view.right, parseColor(a.theme.Status.FG, a.pal.Muted), sideMax)
				center := measure(view.center, base, -1)
				geometry := placeStatusLanes(size.X, left.dims.Size.X, center.dims.Size.X, right.dims.Size.X, gtx.Dp(12))
				if geometry.centerWidth < center.dims.Size.X {
					center = measure(view.center, base, geometry.centerWidth)
					geometry = placeStatusLanes(size.X, left.dims.Size.X, center.dims.Size.X, right.dims.Size.X, gtx.Dp(12))
				}
				paintLane := func(x int, lane measured) {
					y := max(0, (size.Y-lane.dims.Size.Y)/2)
					offset := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
					lane.call.Add(gtx.Ops)
					offset.Pop()
				}
				clipStack := clip.Rect{Max: size}.Push(gtx.Ops)
				paintLane(geometry.leftX, left)
				paintLane(geometry.centerX, center)
				paintLane(geometry.rightX, right)
				clipStack.Pop()
				return layout.Dimensions{Size: size}
			})
		}),
	)
}

func (a *App) layoutInspector(gtx layout.Context, n uilayout.Node) layout.Dimensions {
	return a.layoutInspectorSurface(gtx)
}

func (a *App) vars() map[string]any {
	st := a.rt.ConnectionStatus()
	modelName := ""
	if a.sess != nil && !a.busy {
		modelName = a.sess.Model
	}
	if st.Model != "" {
		modelName = st.Model
	}
	prov := st.Provider
	if prov == "" {
		prov = "none"
	}
	sessID := ""
	tokens := "0"
	turn := ""
	if a.sess != nil {
		sessID = a.sess.ID
	}
	if a.sess != nil && !a.busy {
		tokens = fmt.Sprintf("%d", a.sess.Usage.InputTokens+a.sess.Usage.OutputTokens)
		turn = meta(a.sess.Metadata, "turn")
	}
	v := map[string]any{
		"model":        modelName,
		"provider":     prov,
		"agent":        a.agent,
		"session":      sessID,
		"status":       a.status,
		"status_style": a.statusStyle(),
		"theme":        a.theme.ID,
		"layout":       a.lay.ID,
		"workspace":    a.rt.Cfg.Runtime.Workspace,
		"error":        a.err,
		"project":      filepath.Base(a.rt.Cfg.Runtime.Workspace),
		"tokens":       tokens,
		"turn":         turn,
		"notice": map[string]any{
			"text":  a.notice.Text,
			"tone":  string(a.notice.Tone),
			"style": "notice_" + string(a.notice.Tone),
		},
	}
	if a.ui.intelLangs != "" {
		v["intel"] = map[string]any{"langs": a.ui.intelLangs, "ctags": a.ui.intelCtags, "lsp": a.ui.intelLSP}
	}
	if a.ui.initialized {
		v["initialized"] = "yes"
	} else {
		v["initialized"] = "no"
	}
	for name, count := range a.ui.packCounts {
		v[name] = map[string]any{"count": count}
	}
	return v
}
