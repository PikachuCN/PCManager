import {
  AlertOutlined,
  ArrowLeftOutlined,
  CodeOutlined,
  ControlOutlined,
  CopyOutlined,
  DesktopOutlined,
  EyeOutlined,
  KeyOutlined,
  ReloadOutlined,
  SendOutlined,
} from '@ant-design/icons';
import { history, useAccess, useParams } from '@umijs/max';
import {
  Alert,
  Button,
  Drawer,
  Dropdown,
  Input,
  Popover,
  Result,
  Select,
  Slider,
  Space,
  Spin,
  Tag,
  Tooltip,
  message,
} from 'antd';
import React, { useCallback, useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  buildDesktopWsUrl,
  getDeviceById,
  listDeviceCommands,
  sendDeviceCommand,
} from '@/services/device';

type ConnStatus = 'connecting' | 'live' | 'closed' | 'error';

interface MonitorItem {
  index: number;
  width?: number;
  height?: number;
  primary?: boolean;
}

const VK_MAP: Record<string, number> = {
  Enter: 0x0d,
  Backspace: 0x08,
  Tab: 0x09,
  Escape: 0x1b,
  Space: 0x20,
  Delete: 0x2e,
  Insert: 0x2d,
  ArrowLeft: 0x25,
  ArrowUp: 0x26,
  ArrowRight: 0x27,
  ArrowDown: 0x28,
  Home: 0x24,
  End: 0x23,
  PageUp: 0x21,
  PageDown: 0x22,
  ControlLeft: 0x11,
  ControlRight: 0x11,
  ShiftLeft: 0x10,
  ShiftRight: 0x10,
  AltLeft: 0x12,
  AltRight: 0x12,
  MetaLeft: 0x5b,
  MetaRight: 0x5c,
  CapsLock: 0x14,
  F1: 0x70,
  F2: 0x71,
  F3: 0x72,
  F4: 0x73,
  F5: 0x74,
  F6: 0x75,
  F7: 0x76,
  F8: 0x77,
  F9: 0x78,
  F10: 0x79,
  F11: 0x7a,
  F12: 0x7b,
};

function codeToVk(code: string): number | undefined {
  if (VK_MAP[code] != null) return VK_MAP[code];
  if (/^Key[A-Z]$/.test(code)) return code.charCodeAt(3);
  if (/^Digit[0-9]$/.test(code)) return code.charCodeAt(5);
  return undefined;
}

function isModifierKey(code: string): boolean {
  return /^(Control|Shift|Alt|Meta)/.test(code);
}

function mapMouseButton(b: number): 'left' | 'middle' | 'right' {
  if (b === 2) return 'right';
  if (b === 1) return 'middle';
  return 'left';
}

const RemoteDesktopPage: React.FC = () => {
  const { id } = useParams<{ id: string }>();
  const access = useAccess();

  const wsRef = useRef<WebSocket | null>(null);
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const surfaceRef = useRef<HTMLDivElement | null>(null);
  const frameCounterRef = useRef(0);
  const lastMoveRef = useRef(0);
  const renderingRef = useRef(false);

  const [device, setDevice] = useState<API.Device | null>(null);
  const [status, setStatus] = useState<ConnStatus>('connecting');
  const [errorMsg, setErrorMsg] = useState('');
  const [fps, setFps] = useState(0);
  const [resolution, setResolution] = useState<{ w: number; h: number }>({ w: 0, h: 0 });
  const [screenLocked, setScreenLocked] = useState(false);
  const [monitors, setMonitors] = useState<MonitorItem[]>([{ index: 0, primary: true }]);

  // 默认只读观察模式（静默不打扰）；一键切换键鼠控制模式时被控端顶部弹出红色警示条
  const [controlMode, setControlMode] = useState(false);
  const [monitorIdx, setMonitorIdx] = useState<number>(0);
  const [quality, setQuality] = useState<number>(65);
  const [targetFps, setTargetFps] = useState<number>(10);

  // 剪贴板文本发送
  const [clipText, setClipText] = useState('');
  const [clipOpen, setClipOpen] = useState(false);

  // 侧边远程命令终端抽屉
  const [termOpen, setTermOpen] = useState(false);
  const [termCmd, setTermCmd] = useState('');
  const [termRunning, setTermRunning] = useState(false);
  const [termHistory, setTermHistory] = useState<API.DeviceCommand[]>([]);

  useEffect(() => {
    if (!id) return;
    getDeviceById(id)
      .then((dev) => {
        setDevice(dev);
        if (dev.monitorCount && dev.monitorCount > 1) {
          setMonitors(
            Array.from({ length: dev.monitorCount }, (_, i) => ({
              index: i,
              primary: i === 0,
            })),
          );
        }
      })
      .catch(() => {});
  }, [id]);

  const sendWsJson = useCallback((payload: Record<string, any>) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(payload));
    }
  }, []);

  const drawJpegBlob = useCallback(async (blob: Blob, headerW?: number, headerH?: number) => {
    const canvas = canvasRef.current;
    if (!canvas || renderingRef.current) return;
    renderingRef.current = true;
    try {
      if (typeof createImageBitmap === 'function') {
        const bmp = await createImageBitmap(blob);
        const w = headerW || bmp.width;
        const h = headerH || bmp.height;
        if (canvas.width !== w || canvas.height !== h) {
          canvas.width = w;
          canvas.height = h;
          setResolution({ w, h });
        }
        const ctx = canvas.getContext('2d');
        if (ctx) {
          ctx.drawImage(bmp, 0, 0, w, h);
        }
        bmp.close();
      } else {
        const url = URL.createObjectURL(blob);
        await new Promise<void>((resolve) => {
          const img = new Image();
          img.onload = () => {
            const w = headerW || img.naturalWidth;
            const h = headerH || img.naturalHeight;
            if (canvas.width !== w || canvas.height !== h) {
              canvas.width = w;
              canvas.height = h;
              setResolution({ w, h });
            }
            const ctx = canvas.getContext('2d');
            if (ctx) ctx.drawImage(img, 0, 0, w, h);
            URL.revokeObjectURL(url);
            resolve();
          };
          img.onerror = () => {
            URL.revokeObjectURL(url);
            resolve();
          };
          img.src = url;
        });
      }
      frameCounterRef.current += 1;
      setStatus('live');
    } finally {
      renderingRef.current = false;
    }
  }, []);

  const connectWs = useCallback(() => {
    if (!id) return;
    if (wsRef.current) {
      try {
        wsRef.current.close();
      } catch {}
    }

    setStatus('connecting');
    setErrorMsg('');
    setScreenLocked(false);
    const wsUrl = buildDesktopWsUrl(id, {
      mode: 'observe',
      quality,
      fps: targetFps,
      monitor: monitorIdx,
    });
    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';
    wsRef.current = ws;

    ws.onopen = () => {
      ws.send(
        JSON.stringify({
          type: 'config',
          mode: 'observe',
          monitor: monitorIdx,
          quality,
          fps: targetFps,
        }),
      );
    };

    ws.onmessage = async (event) => {
      if (event.data instanceof ArrayBuffer) {
        const buf = new Uint8Array(event.data);
        if (buf.byteLength < 4) return;

        // 兼容直接裸 JPEG (FF D8) 或 PC-Tunnel 8 字节帧头 [w(2B), h(2B), monIdx(1B), monCount(1B), rsv(2B)] + JPEG
        if (buf[0] === 0xff && buf[1] === 0xd8) {
          await drawJpegBlob(new Blob([buf], { type: 'image/jpeg' }));
        } else if (buf.byteLength >= 8) {
          const dv = new DataView(event.data);
          const w = dv.getUint16(0, false);
          const h = dv.getUint16(2, false);
          const monCount = dv.getUint8(5);
          const flags = dv.getUint8(7);
          const locked = (flags & 1) === 1;
          setScreenLocked(locked);
          if (monCount > 0) {
            setMonitors((prev) =>
              prev.length === monCount
                ? prev
                : Array.from({ length: monCount }, (_, idx) => ({
                    index: idx,
                    primary: idx === 0,
                  })),
            );
          }
          if (!locked && buf.byteLength > 8) {
            await drawJpegBlob(new Blob([buf.subarray(8)], { type: 'image/jpeg' }), w, h);
          } else {
            setStatus('live');
          }
        }
        return;
      }

      if (typeof event.data === 'string') {
        try {
          const msg = JSON.parse(event.data);
          if (msg.type === 'frame' && msg.data) {
            const bin = atob(msg.data);
            const arr = new Uint8Array(bin.length);
            for (let i = 0; i < bin.length; i++) arr[i] = bin.charCodeAt(i);
            await drawJpegBlob(new Blob([arr], { type: 'image/jpeg' }), msg.width, msg.height);
          } else if (msg.type === 'monitors' && Array.isArray(msg.monitors)) {
            setMonitors(msg.monitors);
          } else if (msg.type === 'error') {
            setErrorMsg(msg.message || msg.error || '远控流异常');
            setStatus('error');
          }
        } catch {
          // 忽略非 JSON 文本消息
        }
      }
    };

    ws.onerror = () => {
      setErrorMsg('WebSocket 远程桌面通道建立失败，请确认设备在线且具备观察权限');
      setStatus('error');
    };

    ws.onclose = () => {
      setStatus((prev) => (prev === 'error' ? 'error' : 'closed'));
    };
  }, [id, monitorIdx, quality, targetFps, drawJpegBlob]);

  useEffect(() => {
    connectWs();
    const timer = window.setInterval(() => {
      setFps(frameCounterRef.current);
      frameCounterRef.current = 0;
    }, 1000);

    const handleBeforeUnload = () => {
      if (wsRef.current) {
        try {
          wsRef.current.send(JSON.stringify({ type: 'stop' }));
          wsRef.current.close();
        } catch {}
      }
    };
    window.addEventListener('beforeunload', handleBeforeUnload);

    return () => {
      window.clearInterval(timer);
      window.removeEventListener('beforeunload', handleBeforeUnload);
      if (wsRef.current) {
        try {
          wsRef.current.send(JSON.stringify({ type: 'stop' }));
          wsRef.current.close();
        } catch {}
        wsRef.current = null;
      }
    };
    // 仅设备 ID 变更时重建连接，参数更新通过 WS 增量消息下发
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  // 切换观察 / 键鼠控制模式
  const handleToggleControl = () => {
    if (!access.canRemoteControl) {
      message.warning('当前角色仅具备只读观察权限，无键鼠接管权限 (device:remote:control)');
      return;
    }
    const next = !controlMode;
    setControlMode(next);
    sendWsJson({ type: 'mode', mode: next ? 'control' : 'observe' });
    if (next) {
      message.warning('已切换为键鼠控制模式，被控端顶部已弹出红色远程协助警示条');
      setTimeout(() => surfaceRef.current?.focus(), 0);
    } else {
      message.info('已退回只读观察模式，被控端警示条已自动关闭');
    }
  };

  const applyStreamConfig = (partial: { monitor?: number; quality?: number; fps?: number }) => {
    if (partial.monitor !== undefined) setMonitorIdx(partial.monitor);
    if (partial.quality !== undefined) setQuality(partial.quality);
    if (partial.fps !== undefined) setTargetFps(partial.fps);
    sendWsJson({ type: 'config', ...partial });
  };

  // 鼠标坐标归一化至 0..1
  const normalizePoint = (e: React.MouseEvent) => {
    const canvas = canvasRef.current;
    if (!canvas) return { x: 0, y: 0 };
    const rect = canvas.getBoundingClientRect();
    const x = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width));
    const y = Math.min(1, Math.max(0, (e.clientY - rect.top) / rect.height));
    return { x, y };
  };

  const canSendInput = status === 'live' && controlMode;

  const onMouseMove = (e: React.MouseEvent) => {
    if (!canSendInput) return;
    const now = performance.now();
    if (now - lastMoveRef.current < 35) return;
    lastMoveRef.current = now;
    sendWsJson({ type: 'mouse', action: 'move', ...normalizePoint(e) });
  };

  const onMouseDown = (e: React.MouseEvent) => {
    if (!canSendInput) return;
    surfaceRef.current?.focus();
    sendWsJson({
      type: 'mouse',
      action: 'down',
      button: mapMouseButton(e.button),
      ...normalizePoint(e),
    });
  };

  const onMouseUp = (e: React.MouseEvent) => {
    if (!canSendInput) return;
    sendWsJson({
      type: 'mouse',
      action: 'up',
      button: mapMouseButton(e.button),
      ...normalizePoint(e),
    });
  };

  const onDoubleClick = (e: React.MouseEvent) => {
    if (!canSendInput) return;
    sendWsJson({ type: 'mouse', action: 'dblclick', button: 'left', ...normalizePoint(e) });
  };

  const onWheel = (e: React.WheelEvent) => {
    if (!canSendInput) return;
    sendWsJson({
      type: 'mouse',
      action: 'wheel',
      delta: e.deltaY > 0 ? -120 : 120,
      ...normalizePoint(e),
    });
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (!canSendInput) return;
    e.preventDefault();
    const { code, key } = e;
    if (isModifierKey(code) || e.ctrlKey || e.altKey || e.metaKey) {
      const vk = codeToVk(code);
      if (vk) sendWsJson({ type: 'key', action: 'down', vk });
      return;
    }
    if (key.length === 1) {
      sendWsJson({ type: 'key', action: 'char', char: key });
      return;
    }
    const vk = codeToVk(code);
    if (vk) sendWsJson({ type: 'key', action: 'down', vk });
  };

  const onKeyUp = (e: React.KeyboardEvent) => {
    if (!canSendInput) return;
    e.preventDefault();
    const { code, key } = e;
    if (isModifierKey(code) || e.ctrlKey || e.altKey || e.metaKey) {
      const vk = codeToVk(code);
      if (vk) sendWsJson({ type: 'key', action: 'up', vk });
      return;
    }
    if (key.length === 1) return;
    const vk = codeToVk(code);
    if (vk) sendWsJson({ type: 'key', action: 'up', vk });
  };

  const sendComboKeys = (combo: string, label: string) => {
    if (!canSendInput) {
      message.warning('请先切换至「键鼠控制模式」再发送组合键');
      return;
    }
    sendWsJson({ type: 'hotkey', combo });
    message.success(`已向被控端发送组合键：${label}`);
  };

  const handleSendClipboard = () => {
    if (!canSendInput) {
      message.warning('请先切换至「键鼠控制模式」再发送剪贴板');
      return;
    }
    if (!clipText) return;
    sendWsJson({ type: 'clipboard', text: clipText });
    message.success('剪贴板文本已发送至被控电脑');
    setClipText('');
    setClipOpen(false);
  };

  const loadTermHistory = async () => {
    if (!id) return;
    try {
      const res = await listDeviceCommands(id, { page: 1, pageSize: 15 });
      setTermHistory(normalizePageData<API.DeviceCommand>(res).items);
    } catch {}
  };

  const handleExecTermCmd = async () => {
    if (!id || !termCmd.trim()) return;
    setTermRunning(true);
    try {
      await sendDeviceCommand(id, {
        action: 'exec_shell',
        payload: { command: termCmd.trim() },
        wait: true,
      });
      setTermCmd('');
      message.success('远程命令已执行');
      await loadTermHistory();
    } finally {
      setTermRunning(false);
    }
  };

  const handleExit = () => {
    if (wsRef.current) {
      try {
        wsRef.current.send(JSON.stringify({ type: 'stop' }));
        wsRef.current.close();
      } catch {}
    }
    history.push('/devices/wall');
  };

  return (
    <div
      style={{
        height: '100vh',
        display: 'flex',
        flexDirection: 'column',
        background: '#0b0f19',
        color: '#f8fafc',
        overflow: 'hidden',
      }}
    >
      {/* 顶部远控工具栏 */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          flexWrap: 'wrap',
          gap: 10,
          padding: '8px 16px',
          background: '#111827',
          borderBottom: '1px solid #1f2937',
        }}
      >
        <Space size={10}>
          <Button
            type="text"
            style={{ color: '#e2e8f0' }}
            icon={<ArrowLeftOutlined />}
            onClick={handleExit}
          >
            退出远控
          </Button>
          <DesktopOutlined style={{ color: '#38bdf8' }} />
          <span style={{ fontWeight: 600 }}>
            {device?.deviceName || device?.machineName || device?.hostname || `电脑 #${id}`}
          </span>
          {device?.mcmsAssetCode && (
            <Tag color="geekblue" className="pcm-mono" style={{ margin: 0 }}>
              {device.mcmsAssetCode}
            </Tag>
          )}
          {status === 'live' ? (
            <Tag color={controlMode ? 'red' : 'blue'} style={{ margin: 0 }}>
              {controlMode ? '键鼠控制中' : '只读观察中'} · {fps} FPS
              {resolution.w > 0 ? ` · ${resolution.w}×${resolution.h}` : ''}
              {screenLocked ? ' · 锁屏界面' : ''}
            </Tag>
          ) : status === 'connecting' ? (
            <Tag color="processing" style={{ margin: 0 }}>
              隧道连接中...
            </Tag>
          ) : (
            <Tag color="error" style={{ margin: 0 }}>
              {status === 'closed' ? '连接已断开' : '连接异常'}
            </Tag>
          )}
        </Space>

        <Space size={8} wrap>
          <Tooltip
            title={
              controlMode
                ? '点击切回只读观察模式（自动隐藏被控端红色警示条）'
                : '切换为键鼠控制模式（被控端顶部将显示红色远程协助提示条）'
            }
          >
            <Button
              size="small"
              type="primary"
              danger={controlMode}
              disabled={!access.canRemoteControl}
              icon={controlMode ? <ControlOutlined /> : <EyeOutlined />}
              onClick={handleToggleControl}
            >
              {controlMode ? '退出控制（切回观察）' : '接管键鼠控制'}
            </Button>
          </Tooltip>

          <Select
            size="small"
            value={monitorIdx}
            style={{ width: 130 }}
            onChange={(v) => applyStreamConfig({ monitor: v })}
            options={[
              ...monitors.map((m) => ({
                value: m.index,
                label: `显示器 ${m.index + 1}${m.primary ? ' (主)' : ''}`,
              })),
              ...(monitors.length > 1 ? [{ value: -1, label: '全部显示器' }] : []),
            ]}
          />

          <Space size={4} style={{ fontSize: 12, color: '#94a3b8' }}>
            <span>画质</span>
            <Slider
              min={20}
              max={90}
              step={5}
              value={quality}
              style={{ width: 76, margin: '0 4px' }}
              onChange={(v) => setQuality(v)}
              onChangeComplete={(v) => applyStreamConfig({ quality: v })}
            />
          </Space>

          <Select
            size="small"
            value={targetFps}
            style={{ width: 84 }}
            onChange={(v) => applyStreamConfig({ fps: v })}
            options={[5, 8, 10, 15, 20].map((v) => ({ value: v, label: `${v} fps` }))}
          />

          <Dropdown
            menu={{
              items: [
                {
                  key: 'cad',
                  label: 'Ctrl + Alt + Del (安全选项)',
                  onClick: () => sendComboKeys('ctrl_alt_del', 'Ctrl+Alt+Del'),
                },
                {
                  key: 'lock',
                  label: 'Win + L (立即锁屏)',
                  onClick: () => sendComboKeys('lock', 'Win+L'),
                },
                {
                  key: 'taskmgr',
                  label: 'Ctrl + Shift + Esc (任务管理器)',
                  onClick: () => sendComboKeys('taskmgr', 'Ctrl+Shift+Esc'),
                },
                {
                  key: 'alttab',
                  label: 'Alt + Tab (切换窗口)',
                  onClick: () => sendComboKeys('alt_tab', 'Alt+Tab'),
                },
                {
                  key: 'wind',
                  label: 'Win + D (显示桌面)',
                  onClick: () => sendComboKeys('win_d', 'Win+D'),
                },
              ],
            }}
          >
            <Button size="small" icon={<KeyOutlined />}>
              组合键
            </Button>
          </Dropdown>

          <Popover
            trigger="click"
            open={clipOpen}
            onOpenChange={setClipOpen}
            title="向被控端发送剪贴板文本"
            content={
              <Space direction="vertical" style={{ width: 280 }}>
                <Input.TextArea
                  rows={3}
                  placeholder="粘贴要发送到远端电脑剪贴板的文本"
                  value={clipText}
                  onChange={(e) => setClipText(e.target.value)}
                />
                <Button type="primary" size="small" block onClick={handleSendClipboard}>
                  发送到远端剪贴板
                </Button>
              </Space>
            }
          >
            <Button size="small" icon={<CopyOutlined />}>
              剪贴板
            </Button>
          </Popover>

          {access.canDeviceCommand && (
            <Button
              size="small"
              icon={<CodeOutlined />}
              onClick={() => {
                setTermOpen(true);
                loadTermHistory();
              }}
            >
              远程终端
            </Button>
          )}

          <Button size="small" icon={<ReloadOutlined />} onClick={connectWs}>
            重连
          </Button>
        </Space>
      </div>

      {/* 被控端警示条状态提示栏 */}
      <div
        style={{
          padding: '5px 16px',
          fontSize: 12,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          background: controlMode ? 'rgba(220, 38, 38, 0.22)' : 'rgba(30, 58, 138, 0.25)',
          borderBottom: controlMode
            ? '1px solid rgba(239, 68, 68, 0.45)'
            : '1px solid rgba(59, 130, 246, 0.25)',
          color: controlMode ? '#fca5a5' : '#93c5fd',
        }}
      >
        <Space size={8}>
          <AlertOutlined />
          {controlMode ? (
            <span>
              <b>键鼠接管模式已激活</b> — 被控电脑屏幕顶部正显示红色置顶穿透提示条：「IT
              运维管理员正在远程协助本机」，所有键鼠操作将实时同步。
            </span>
          ) : (
            <span>
              <b>当前为静默只读观察模式</b> — 仅实时观看屏幕画面，不注入鼠标键盘且不打扰员工日常工作。
            </span>
          )}
        </Space>
        <span style={{ color: '#94a3b8' }}>离开页面将自动关闭 Smux 0x02 桌面流</span>
      </div>

      {/* 主画布视口 */}
      <div
        ref={surfaceRef}
        tabIndex={0}
        onKeyDown={onKeyDown}
        onKeyUp={onKeyUp}
        onMouseMove={onMouseMove}
        onMouseDown={onMouseDown}
        onMouseUp={onMouseUp}
        onDoubleClick={onDoubleClick}
        onWheel={onWheel}
        onContextMenu={(e) => e.preventDefault()}
        style={{
          flex: 1,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          overflow: 'hidden',
          outline: 'none',
          position: 'relative',
          cursor: canSendInput ? 'crosshair' : 'default',
        }}
      >
        <canvas
          ref={canvasRef}
          style={{
            maxWidth: '100%',
            maxHeight: '100%',
            objectFit: 'contain',
            display: status === 'live' ? 'block' : 'none',
            boxShadow: '0 0 40px rgba(0,0,0,0.65)',
          }}
        />

        {status !== 'live' && (
          <div style={{ textAlign: 'center', maxWidth: 460 }}>
            {status === 'error' || status === 'closed' ? (
              <Result
                status="warning"
                title={
                  <span style={{ color: '#f8fafc' }}>
                    {status === 'closed' ? '远程桌面会话已断开' : '无法建立远程桌面连接'}
                  </span>
                }
                subTitle={
                  <span style={{ color: '#94a3b8' }}>
                    {errorMsg || '请检查受管电脑是否在线、桌面托盘是否活跃'}
                  </span>
                }
                extra={
                  <Space>
                    <Button type="primary" onClick={connectWs}>
                      重新连接
                    </Button>
                    <Button onClick={handleExit}>返回设备墙</Button>
                  </Space>
                }
              />
            ) : (
              <div>
                <Spin size="large" />
                <div style={{ marginTop: 16, color: '#94a3b8' }}>
                  正在通过 PC-Tunnel (Smux 0x02) 请求实时桌面画面流...
                </div>
              </div>
            )}
          </div>
        )}
      </div>

      {/* 侧边远程命令终端抽屉 */}
      <Drawer
        title={`远程命令终端 — ${device?.hostname || `#${id}`}`}
        open={termOpen}
        onClose={() => setTermOpen(false)}
        width={540}
        destroyOnClose
      >
        <Space direction="vertical" style={{ width: '100%' }} size={14}>
          <Alert
            type="info"
            showIcon
            message="命令经由服务端异步下发到 PCManagerService 系统服务执行，下方实时查看最新历史输出。"
          />
          <Space.Compact style={{ width: '100%' }}>
            <Input
              className="pcm-mono"
              placeholder="输入 PowerShell / CMD 命令"
              value={termCmd}
              onChange={(e) => setTermCmd(e.target.value)}
              onPressEnter={handleExecTermCmd}
            />
            <Button
              type="primary"
              icon={<SendOutlined />}
              loading={termRunning}
              onClick={handleExecTermCmd}
            >
              执行
            </Button>
          </Space.Compact>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span style={{ fontWeight: 600 }}>最近命令回显</span>
            <Button size="small" icon={<ReloadOutlined />} onClick={loadTermHistory}>
              刷新回显
            </Button>
          </div>

          {termHistory.map((item) => (
            <div
              key={item.id}
              style={{
                border: '1px solid #e2e8f0',
                borderRadius: 8,
                padding: 10,
                background: '#fafafa',
              }}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 6 }}>
                <span className="pcm-mono" style={{ fontWeight: 600, fontSize: 12 }}>
                  $ {item.payload || item.action}
                </span>
                <Tag
                  color={
                    item.status === 'success'
                      ? 'green'
                      : item.status === 'failed'
                      ? 'red'
                      : 'blue'
                  }
                >
                  {item.status}
                </Tag>
              </div>
              <div className="pcm-terminal" style={{ maxHeight: 160 }}>
                {item.result || item.errorMsg || '等待客户端返回输出...'}
              </div>
            </div>
          ))}
        </Space>
      </Drawer>
    </div>
  );
};

export default RemoteDesktopPage;
