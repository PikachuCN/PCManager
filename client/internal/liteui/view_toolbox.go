package liteui

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/pcmanager/pcmanager-agent/internal/ops"
)

func navMeta(nav NavSection) (title, subtitle string) {
	switch nav {
	case NavBackup:
		return "备份与还原", "完整自包含复制备份（Retention=1，不依赖硬链接）与非破坏还原"
	case NavMigration:
		return "目录迁移", "先复制校验再更新 User Shell Folders / 应用目录配置"
	case NavActivation:
		return "系统激活", "查询 Windows 系统授权状态并执行企业 KMS 激活（GBK/ANSI 零乱码）"
	case NavNetDiag:
		return "网络诊断", "Win32 iphlpapi 免提权 ICMP 连续测速与原生 GPU 延迟折线图"
	case NavServer:
		return "服务器配置", "管理接入地址、注册口令、本地运维口令与最近运行日志"
	default:
		return "IT 运维工具", ""
	}
}

func (c *Controller) renderToolContent(ctx *ui.Context, snap viewSnapshot, p Palette) {
	title, subtitle := navMeta(snap.activeNav)

	// 右侧工具区顶部标题栏
	ui.Row(ctx).
		FillWidth().
		Padding(12, 16, 8, 16).
		Gap(10).
		AlignItems(ui.Center).
		BorderColor(p.Border).
		BorderWidth(0, 0, 1, 0).
		Children(func() {
			ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(ctx, title).FontSize(14).FontWeight(600).TextColor(p.TextPrimary).SingleLine()
				if subtitle != "" {
					ui.Text(ctx, subtitle).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
				}
			})

			if !snap.status.ServiceInstalled {
				ui.Box(ctx).Padding(2, 8).Radius(5).Background(p.AmberBg).Border(1, p.AmberBorder).Shrink(0).Children(func() {
					ui.Text(ctx, "未安装服务 · 直接可用").FontSize(10.5).FontWeight(500).TextColor(p.Amber).SingleLine()
				})
			} else if snap.toolboxUnlocked {
				ui.Box(ctx).Padding(2, 8).Radius(5).Background(p.EmeraldBg).Border(1, p.EmeraldBorder).Shrink(0).Children(func() {
					ui.Text(ctx, "已通过口令验证").FontSize(10.5).FontWeight(500).TextColor(p.Emerald).SingleLine()
				})
			} else {
				ui.Box(ctx).Padding(2, 8).Radius(5).Background(p.InsetBg).Border(1, p.Border).Shrink(0).Children(func() {
					ui.Text(ctx, "口令保护已锁定").FontSize(10.5).FontWeight(500).TextColor(p.TextMuted).SingleLine()
				})
			}
		})

	if snap.status.ServiceInstalled && !snap.toolboxUnlocked {
		c.renderUnlockGate(ctx, snap, p)
		return
	}

	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Padding(12, 16, 14, 16).
		Children(func() {
			switch snap.activeNav {
			case NavBackup:
				c.renderBackupSection(ctx, snap, p)
			case NavMigration:
				c.renderMigrationSection(ctx, snap, p)
			case NavActivation:
				c.renderActivationSection(ctx, snap, p)
			case NavNetDiag:
				c.renderNetDiagSection(ctx, snap, p)
			case NavServer:
				c.renderServerSection(ctx, snap, p)
			}
		})
}

func (c *Controller) renderUnlockGate(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Column(ctx).
		Grow(1).
		FillWidth().
		Center().
		Padding(20).
		Children(func() {
			ui.Column(ctx).
				Width(380).
				Padding(20).
				Gap(12).
				Radius(12).
				Background(p.CardBg).
				Border(1, p.Border).
				Children(func() {
					ui.Row(ctx).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(ctx, iconLock).Size(16, 16).TextColor(p.Accent)
						ui.Text(ctx, "请输入本地 IT 管理口令").FontSize(14).FontWeight(600).TextColor(p.TextPrimary)
					})
					hint := "服务守护态下执行本地备份、迁移、激活与服务端改绑需先验密"
					if snap.status.DefaultPassword {
						hint = "当前使用初始默认口令（首次解锁后建议在服务器配置页修改）"
					}
					ui.Text(ctx, hint).FontSize(11).TextColor(p.TextMuted)

					ui.Row(ctx).
						FillWidth().
						Height(34).
						PaddingX(10).
						Radius(8).
						Background(p.InsetBg).
						Border(1, p.BorderStrong).
						AlignItems(ui.Center).
						Children(func() {
							ui.TextInputBase(ctx, &c.passwordInput).
								Password().
								Placeholder("输入管理口令...").
								Grow(1).
								MinWidth(0).
								FontSize(12.5).
								Label("运维口令输入框")
						})

					unlockBtn := ui.ButtonBase(ctx).
						FillWidth().
						Height(34).
						Radius(8).
						Background(p.AccentBg).
						Border(1, p.AccentBorder).
						Cursor(ui.CursorPointer).
						Label("解锁工具箱")
					if unlockBtn.Hovered() {
						unlockBtn.Border(1, p.Accent)
					}
					unlockBtn.Children(func() {
						ui.Text(ctx, "验证并解锁").FontSize(12.5).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if unlockBtn.Clicked() {
						c.triggerUnlockToolbox()
					}
				})
		})
}

func (c *Controller) renderBackupSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：勾选备份来源目录 + 空间预估 + 执行按钮
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(9).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "待备份数据目录").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)

				ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Gap(6).Children(func() {
					for _, t := range snap.backupTargets {
						tgt := t
						checked := snap.selectedBackups[tgt.Key]
						rowBtn := ui.ButtonBase(ctx).
							FillWidth().
							Height(34).
							PaddingX(9).
							Gap(8).
							Radius(7).
							Background(p.InsetBg).
							Border(1, p.Border).
							Justify(ui.Start).
							AlignItems(ui.Center).
							Disabled(!tgt.Exists).
							Cursor(ui.CursorPointer).
							Label("勾选备份-" + tgt.Key)
						rowBtn.Children(func() {
							boxBg := p.CardBg
							boxBorder := p.BorderStrong
							if checked && tgt.Exists {
								boxBg = p.AccentBg
								boxBorder = p.AccentBorder
							}
							ui.Box(ctx).Size(14, 14).Radius(4).Background(boxBg).Border(1, boxBorder).Center().Shrink(0).Children(func() {
								if checked && tgt.Exists {
									ui.Icon(ctx, iconCheck).Size(9, 9).TextColor(p.Accent)
								}
							})
							ui.Text(ctx, tgt.DisplayName).FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine().Shrink(0)
							ui.Text(ctx, tgt.SourcePath).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
						})
						if rowBtn.Clicked() {
							c.toggleBackupTarget(tgt.Key)
						}
					}
				})

				if snap.backupAnalysis != nil {
					a := snap.backupAnalysis
					ui.Box(ctx).FillWidth().Padding(8, 10).Radius(7).Background(p.InsetBg).Border(1, p.Border).Children(func() {
						ui.Text(ctx, fmt.Sprintf("预估：完整复制需 %s | 唯一物理 %s | 硬链接 %d 个",
							ops.FormatBytes(a.TotalLogicalBytes), ops.FormatBytes(a.UniqueBytes), a.HardlinkedFiles)).
							FontSize(10.5).TextColor(p.TextSecondary)
					})
				}

				ui.Row(ctx).FillWidth().Gap(8).Children(func() {
					anBtn := ui.ButtonBase(ctx).
						Grow(1).Height(32).Radius(7).Background(p.InsetBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("空间预估")
					anBtn.Children(func() {
						ui.Text(ctx, "空间预估").FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
					})
					if anBtn.Clicked() {
						c.triggerAnalyzeBackup()
					}

					goBtn := ui.ButtonBase(ctx).
						Grow(1).Height(32).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("开始备份")
					goBtn.Children(func() {
						txt := "开始备份"
						if snap.busyAction == "backup" {
							txt = "备份中..."
						}
						ui.Text(ctx, txt).FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if goBtn.Clicked() {
						c.triggerRunBackup()
					}
				})
			})

		// 右栏：目标盘选择 + 历史副本非破坏还原
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Gap(10).
			Children(func() {
				ui.Column(ctx).
					FillWidth().
					Padding(12, 14).
					Gap(8).
					Radius(10).
					Background(p.CardBg).
					Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "目标盘路径（支持 exFAT U 盘 / 移动硬盘）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						ui.Row(ctx).
							FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
							Children(func() {
								ui.TextInputBase(ctx, &c.backupDestInput).
									Placeholder(`例如 D:\ 或 E:\`).
									Grow(1).MinWidth(0).FontSize(12).Label("备份目标路径")
							})

						if len(snap.drives) > 0 {
							ui.Row(ctx).FillWidth().Gap(5).Wrap().Children(func() {
								for _, drv := range snap.drives {
									d := drv
									chip := ui.ButtonBase(ctx).
										Height(24).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
										Label("选择盘符-" + d.Root)
									if chip.Hovered() {
										chip.Background(p.InsetBgHover)
									}
									chip.Children(func() {
										ui.Text(ctx, fmt.Sprintf("%s (%s 可用 %s)", d.Root, d.DriveType, ops.FormatBytes(d.FreeBytes))).
											FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
									})
									if chip.Clicked() {
										c.backupDestInput = d.Root
										c.loadNavDataAsync(NavBackup)
									}
								}
							})
						}
					})

				ui.Column(ctx).
					Grow(1).
					MinHeight(0).
					FillWidth().
					Padding(12, 14).
					Gap(8).
					Radius(10).
					Background(p.CardBg).
					Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "目标盘历史备份（非破坏还原默认跳过已存在文件）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						if len(snap.existingBackups) == 0 {
							ui.Text(ctx, "当前路径未检测到 PCManager_Backup 历史副本").FontSize(11).TextColor(p.TextMuted)
							return
						}
						ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Gap(6).Children(func() {
							for _, bk := range snap.existingBackups {
								item := bk
								ui.Row(ctx).FillWidth().Padding(8, 10).Gap(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
									ui.Column(ctx).Grow(1).MinWidth(0).Gap(1).Children(func() {
										ui.Text(ctx, item.Name).FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")
										ui.Text(ctx, fmt.Sprintf("%s · %s", item.Manifest.CreatedAt, ops.FormatBytes(item.Manifest.LogicalBytes))).
											FontSize(10.5).TextColor(p.TextMuted).SingleLine()
									})
									rstBtn := ui.ButtonBase(ctx).
										Height(26).PaddingX(9).Radius(6).Background(p.EmeraldBg).Border(1, p.EmeraldBorder).Cursor(ui.CursorPointer).
										Disabled(snap.busyAction != "").Label("非破坏还原-" + item.Name)
									rstBtn.Children(func() {
										ui.Text(ctx, "非破坏还原").FontSize(11).FontWeight(600).TextColor(p.Emerald).SingleLine()
									})
									if rstBtn.Clicked() {
										c.triggerRestoreBackup(item.FullPath)
									}
								})
							}
						})
					})
			})
	})
}

func (c *Controller) renderMigrationSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：可迁移目录列表
		ui.Column(ctx).
			Grow(11).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(8).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "可迁移用户与办公目录").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Gap(7).Children(func() {
					for _, mt := range snap.migrationTargets {
						tgt := mt
						ui.Row(ctx).
							FillWidth().Padding(9, 10).Gap(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
							Children(func() {
								ui.Column(ctx).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(ctx, tgt.DisplayName).FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary)
									ui.Text(ctx, tgt.CurrentPath).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
								})
								btn := ui.ButtonBase(ctx).
									Height(28).PaddingX(10).Radius(6).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
									Disabled(!tgt.Exists || snap.busyAction != "").Label("迁移-" + tgt.Key)
								btn.Children(func() {
									ui.Text(ctx, "安全迁移").FontSize(11).FontWeight(600).TextColor(p.Accent).SingleLine()
								})
								if btn.Clicked() {
									c.triggerMigrateTarget(tgt)
								}
							})
					}
				})
			})

		// 右栏：目标路径 + 快捷盘符 + 迁移安全说明
		ui.Column(ctx).
			Grow(9).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(10).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "迁移目标根路径").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Row(ctx).
					FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
					Children(func() {
						ui.TextInputBase(ctx, &c.migrateDestInput).
							Placeholder(`例如 D:\UserData`).
							Grow(1).MinWidth(0).FontSize(12).Label("迁移目标路径")
					})

				if len(snap.drives) > 0 {
					ui.Row(ctx).FillWidth().Gap(5).Wrap().Children(func() {
						for _, drv := range snap.drives {
							d := drv
							chip := ui.ButtonBase(ctx).
								Height(24).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
								Label("迁移盘符-" + d.Root)
							if chip.Hovered() {
								chip.Background(p.InsetBgHover)
							}
							chip.Children(func() {
								ui.Text(ctx, fmt.Sprintf("%s (可用 %s)", d.Root, ops.FormatBytes(d.FreeBytes))).
									FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
							})
							if chip.Clicked() {
								c.migrateDestInput = d.Root
							}
						}
					})
				}

				ui.Column(ctx).FillWidth().Padding(10).Gap(5).Radius(8).Background(p.InsetBg).Border(1, p.Border).Children(func() {
					ui.Text(ctx, "安全迁移保护规则").FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary)
					ui.Text(ctx, "1. 先执行完整复制并逐文件大小校验，避免中断导致丢数。").FontSize(10.5).TextColor(p.TextMuted)
					ui.Text(ctx, "2. 校验无误后更新注册表 User Shell Folders / 应用配置指向。").FontSize(10.5).TextColor(p.TextMuted)
					ui.Text(ctx, "3. 默认保留源目录副本，确认业务正常后可手动释放旧空间。").FontSize(10.5).TextColor(p.TextMuted)
				})
			})
	})
}

func (c *Controller) renderActivationSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：系统授权详情
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(10).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Row(ctx).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(ctx, iconShield).Size(14, 14).TextColor(p.Accent)
						ui.Text(ctx, "Windows 系统授权状态").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
					})
					ui.Spacer(ctx)
					refBtn := ui.ButtonBase(ctx).
						Height(26).PaddingX(9).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("刷新激活状态")
					refBtn.Children(func() {
						ui.Text(ctx, "刷新状态").FontSize(11).TextColor(p.TextSecondary).SingleLine()
					})
					if refBtn.Clicked() {
						c.triggerRefreshActivation()
					}
				})

				if st := snap.activationStatus; st != nil {
					statusCol := p.Amber
					statusBg := p.AmberBg
					statusBorder := p.AmberBorder
					if st.Activated {
						statusCol = p.Emerald
						statusBg = p.EmeraldBg
						statusBorder = p.EmeraldBorder
					}
					ui.Column(ctx).FillWidth().Padding(12).Gap(8).Radius(8).Background(p.InsetBg).Border(1, p.Border).Children(func() {
						ui.Row(ctx).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
							ui.Text(ctx, nonEmpty(st.OSCaption, "Windows 操作系统")).FontSize(12.5).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...").Grow(1).MinWidth(0)
							ui.Box(ctx).Padding(2, 8).Radius(5).Background(statusBg).Border(1, statusBorder).Shrink(0).Children(func() {
								ui.Text(ctx, st.LicenseStatusText).FontSize(11).FontWeight(600).TextColor(statusCol).SingleLine()
							})
						})
						ui.Text(ctx, "授权通道："+nonEmpty(st.Channel, "--")).FontSize(11).TextColor(p.TextSecondary)
						ui.Text(ctx, "产品密钥尾号："+nonEmpty(st.PartialProductKey, "--")).FontSize(11).TextColor(p.TextSecondary)
						ui.Text(ctx, "当前 KMS 主机："+nonEmpty(st.KMSServer, "--")).FontSize(11).TextColor(p.TextSecondary)
						ui.Text(ctx, fmt.Sprintf("宽限剩余天数：%d 天", st.GraceDays)).FontSize(11).TextColor(p.TextSecondary)
					})
				} else {
					ui.Text(ctx, "点击「刷新状态」查询当前系统授权详情").FontSize(11).TextColor(p.TextMuted)
				}
			})

		// 右栏：企业 KMS 激活与输出
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(10).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Text(ctx, "企业 KMS 服务器激活").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
				ui.Row(ctx).FillWidth().Gap(8).Children(func() {
					ui.Row(ctx).Grow(1).MinWidth(0).Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
						ui.TextInputBase(ctx, &c.kmsServerInput).Placeholder("kms.03k.org").Grow(1).MinWidth(0).FontSize(12).Label("KMS服务器输入框")
					})
					kmsBtn := ui.ButtonBase(ctx).
						Height(32).PaddingX(12).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
						Disabled(snap.busyAction != "").Label("执行KMS激活")
					kmsBtn.Children(func() {
						lbl := "企业 KMS 激活"
						if snap.busyAction == "act-kms" {
							lbl = "激活中..."
						}
						ui.Text(ctx, lbl).FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
					})
					if kmsBtn.Clicked() {
						c.triggerActivateKMS()
					}
				})

				ui.Column(ctx).
					Grow(1).
					MinHeight(0).
					FillWidth().
					Padding(10).
					Gap(4).
					Radius(8).
					Background(p.InsetBg).
					Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "激活命令输出日志").FontSize(11).FontWeight(600).TextColor(p.TextSecondary)
						if snap.activationLog == "" {
							ui.Text(ctx, "尚未执行激活命令；输出将按系统 ANSI/GBK 代码页自动解码").FontSize(10.5).TextColor(p.TextMuted)
						} else {
							ui.Scroll(ctx).Grow(1).MinHeight(0).FillWidth().Children(func() {
								ui.Text(ctx, snap.activationLog).FontSize(10.5).TextColor(p.TextSecondary)
							})
						}
					})
			})
	})
}

func (c *Controller) renderNetDiagSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	st := snap.pingStats
	ui.Column(ctx).
		Grow(1).
		MinHeight(0).
		FillWidth().
		Padding(12, 14).
		Gap(10).
		Radius(10).
		Background(p.CardBg).
		Border(1, p.Border).
		Children(func() {
			ui.Row(ctx).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Row(ctx).Grow(1).MinWidth(0).Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
					ui.TextInputBase(ctx, &c.pingHostInput).Placeholder("输入 IP 或域名，如 223.5.5.5").Grow(1).MinWidth(0).FontSize(12).Label("测速主机输入框")
				})
				for _, preset := range []string{"223.5.5.5", "114.114.114.114", "119.29.29.29"} {
					host := preset
					pBtn := ui.ButtonBase(ctx).
						Height(30).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).
						Label("测速预设-" + host)
					if pBtn.Hovered() {
						pBtn.Background(p.InsetBgHover)
					}
					pBtn.Children(func() {
						ui.Text(ctx, host).FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
					})
					if pBtn.Clicked() {
						c.pingHostInput = host
						c.Invalidate()
					}
				}

				bg := p.EmeraldBg
				border := p.EmeraldBorder
				txtCol := p.Emerald
				btnLabel := "开始测速"
				if snap.pingRunning {
					bg = p.RoseBg
					border = p.RoseBorder
					txtCol = p.Rose
					btnLabel = "停止测速"
				}
				pingBtn := ui.ButtonBase(ctx).
					Height(32).PaddingX(14).Radius(7).Background(bg).Border(1, border).Cursor(ui.CursorPointer).Label("切换ICMP测速")
				pingBtn.Children(func() {
					ui.Text(ctx, btnLabel).FontSize(11.5).FontWeight(600).TextColor(txtCol).SingleLine()
				})
				if pingBtn.Clicked() {
					c.triggerTogglePing()
				}
			})

			// 宽幅原生 GPU 自绘延迟折线图（StrokePolyline + 网格基准线）
			ui.Box(ctx).
				Grow(1).
				MinHeight(180).
				FillWidth().
				Radius(8).
				Background(p.InsetBg).
				Border(1, p.Border).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					drawPingSparkline(pt, r, st.Samples, p)
				})

			// 延迟与丢包统计栏
			ui.Row(ctx).FillWidth().Gap(8).Children(func() {
				renderMetricChip(ctx, p, "当前延迟", fmtMs(st.LastMs))
				renderMetricChip(ctx, p, "平均延迟", fmtMs(st.AvgMs))
				renderMetricChip(ctx, p, "最大延迟", fmtMs(st.MaxMs))
				renderMetricChip(ctx, p, "网络抖动", fmtMs(st.JitterMs))
				renderMetricChip(ctx, p, "丢包率", fmt.Sprintf("%.1f%%", st.LossPercent))
				renderMetricChip(ctx, p, "解析地址", nonEmpty(st.ResolvedIP, "--"))
			})
		})
}

func drawPingSparkline(pt *ui.Painter, r ui.Rect, samples []ops.PingSample, p Palette) {
	padX, padY := float32(12), float32(16)
	chartW := r.W - padX*2
	chartH := r.H - padY*2
	if chartW <= 4 || chartH <= 4 {
		return
	}
	for i := 0; i < 4; i++ {
		y := r.Y + padY + chartH*float32(i)/3.0
		pt.Line(r.X+padX, y, r.X+r.W-padX, y, 1, p.ChartGrid)
	}
	if len(samples) == 0 {
		pt.Text(r.X+padX, r.Y+r.H/2-6, "点击「开始测速」绘制实时 ICMP 延迟曲线", 11.5, p.TextMuted)
		return
	}

	maxRTT := 20.0
	for _, s := range samples {
		if s.Success && s.RTTMs > maxRTT {
			maxRTT = s.RTTMs
		}
	}
	maxRTT = math.Ceil(maxRTT/10.0) * 10.0

	denom := float32(len(samples) - 1)
	if denom < 1 {
		denom = 1
	}
	flushRun := func(run [][2]float32) {
		if len(run) >= 2 {
			pt.StrokePolyline(run, 2, p.ChartLine)
		}
		if len(run) == 1 {
			pt.Fill(ui.Rect{X: run[0][0] - 2.5, Y: run[0][1] - 2.5, W: 5, H: 5}, p.ChartLine, 2.5)
		}
	}
	var run [][2]float32
	for i, s := range samples {
		x := r.X + padX + chartW*(float32(i)/denom)
		if !s.Success {
			flushRun(run)
			run = run[:0]
			pt.Fill(ui.Rect{X: x - 2.5, Y: r.Y + r.H - padY - 5, W: 5, H: 5}, p.Rose, 2.5)
			continue
		}
		norm := float32(s.RTTMs / maxRTT)
		if norm > 1 {
			norm = 1
		}
		y := r.Y + padY + chartH*(1.0-norm)
		run = append(run, [2]float32{x, y})
	}
	flushRun(run)
	pt.Text(r.X+padX, r.Y+4, fmt.Sprintf("峰值 %.0f ms", maxRTT), 10, p.TextMuted)
}

func renderMetricChip(ctx *ui.Context, p Palette, title, val string) {
	ui.Column(ctx).
		Grow(1).MinWidth(0).Padding(8, 8).Gap(2).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).
		Children(func() {
			ui.Text(ctx, title).FontSize(10).TextColor(p.TextMuted).SingleLine()
			ui.Text(ctx, val).FontSize(11.5).FontWeight(600).TextColor(p.TextPrimary).SingleLine().Ellipsis("...")
		})
}

func (c *Controller) renderServerSection(ctx *ui.Context, snap viewSnapshot, p Palette) {
	ui.Row(ctx).Grow(1).MinHeight(0).FillWidth().Gap(12).Children(func() {
		// 左栏：服务端接入配置 + 修改运维口令
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Gap(10).
			Children(func() {
				ui.Column(ctx).
					FillWidth().Padding(12, 14).Gap(8).Radius(10).Background(p.CardBg).Border(1, p.Border).
					Children(func() {
						ui.Row(ctx).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Icon(ctx, iconServer).Size(14, 14).TextColor(p.Accent)
							ui.Text(ctx, "服务端接入与 HardwareUUID").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						})
						ui.Text(ctx, "HardwareUUID："+nonEmpty(snap.status.HardwareUUID, "--")).FontSize(10.5).TextColor(p.TextMuted).SingleLine().Ellipsis("...")

						ui.Row(ctx).FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
							ui.TextInputBase(ctx, &c.serverURLInput).Placeholder("https://pc.example.com").Grow(1).MinWidth(0).FontSize(12).Label("服务端URL输入框")
						})
						ui.Row(ctx).FillWidth().Height(32).PaddingX(9).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
							ui.TextInputBase(ctx, &c.enrollTokenInput).Placeholder("注册口令 EnrollmentToken").Grow(1).MinWidth(0).FontSize(12).Label("注册口令输入框")
						})
						if snap.connectivityMsg != "" {
							ui.Text(ctx, snap.connectivityMsg).FontSize(10.5).TextColor(p.TextSecondary)
						}

						ui.Row(ctx).FillWidth().Gap(8).Children(func() {
							testBtn := ui.ButtonBase(ctx).
								Grow(1).Height(32).Radius(7).Background(p.InsetBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
								Disabled(snap.busyAction != "").Label("测试连通性")
							testBtn.Children(func() {
								ui.Text(ctx, "测试连通性").FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
							})
							if testBtn.Clicked() {
								c.triggerTestConnectivity()
							}

							saveBtn := ui.ButtonBase(ctx).
								Grow(1).Height(32).Radius(7).Background(p.AccentBg).Border(1, p.AccentBorder).Cursor(ui.CursorPointer).
								Disabled(snap.busyAction != "").Label("保存服务器配置")
							saveBtn.Children(func() {
								ui.Text(ctx, "保存并重连").FontSize(11.5).FontWeight(600).TextColor(p.Accent).SingleLine()
							})
							if saveBtn.Clicked() {
								c.triggerSaveServerConfig()
							}
						})
					})

				ui.Column(ctx).
					FillWidth().Padding(12, 14).Gap(8).Radius(10).Background(p.CardBg).Border(1, p.Border).
					Children(func() {
						ui.Text(ctx, "修改本地 IT 运维口令（PBKDF2-SHA256）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
						ui.Row(ctx).FillWidth().Gap(6).Children(func() {
							ui.Row(ctx).Grow(1).MinWidth(0).Height(30).PaddingX(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
								ui.TextInputBase(ctx, &c.oldPasswordInput).Password().Placeholder("当前口令").Grow(1).MinWidth(0).FontSize(11.5).Label("旧口令输入框")
							})
							ui.Row(ctx).Grow(1).MinWidth(0).Height(30).PaddingX(8).Radius(7).Background(p.InsetBg).Border(1, p.Border).AlignItems(ui.Center).Children(func() {
								ui.TextInputBase(ctx, &c.newPasswordInput).Password().Placeholder("新口令").Grow(1).MinWidth(0).FontSize(11.5).Label("新口令输入框")
							})
							pwdBtn := ui.ButtonBase(ctx).
								Height(30).PaddingX(10).Radius(7).Background(p.InsetBg).Border(1, p.BorderStrong).Cursor(ui.CursorPointer).
								Disabled(snap.busyAction != "").Label("修改运维口令")
							pwdBtn.Children(func() {
								ui.Text(ctx, "更新").FontSize(11.5).FontWeight(500).TextColor(p.TextPrimary).SingleLine()
							})
							if pwdBtn.Clicked() {
								c.triggerChangePassword()
							}
						})
					})
			})

		// 右栏：最近运行日志（环形缓冲）
		ui.Column(ctx).
			Grow(10).
			MinWidth(0).
			FillHeight().
			Padding(12, 14).
			Gap(8).
			Radius(10).
			Background(p.CardBg).
			Border(1, p.Border).
			Children(func() {
				ui.Row(ctx).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(ctx, "最近运行日志（环形缓冲）").FontSize(12).FontWeight(600).TextColor(p.TextPrimary)
					ui.Spacer(ctx)
					refBtn := ui.ButtonBase(ctx).Height(24).PaddingX(8).Radius(6).Background(p.InsetBg).Border(1, p.Border).Cursor(ui.CursorPointer).Label("刷新日志")
					refBtn.Children(func() {
						ui.Text(ctx, "刷新").FontSize(10.5).TextColor(p.TextSecondary).SingleLine()
					})
					if refBtn.Clicked() {
						c.loadNavDataAsync(NavServer)
					}
				})

				ui.Scroll(ctx).
					Grow(1).
					MinHeight(0).
					FillWidth().
					Padding(8, 10).
					Gap(4).
					Radius(8).
					Background(p.InsetBg).
					Border(1, p.Border).
					Children(func() {
						if len(snap.logLines) == 0 {
							ui.Text(ctx, "暂无运行日志").FontSize(11).TextColor(p.TextMuted)
							return
						}
						for _, ln := range snap.logLines {
							ui.Text(ctx, ln).FontSize(10).TextColor(p.TextMuted).SingleLine().Ellipsis("...")
						}
					})
			})
	})
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}

func fmtMs(v float64) string {
	if v <= 0 {
		return "--"
	}
	if v < 10 {
		return fmt.Sprintf("%.1f ms", v)
	}
	return fmt.Sprintf("%.0f ms", v)
}
