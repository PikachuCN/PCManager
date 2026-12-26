import {
  DesktopOutlined,
  DownloadOutlined,
  InfoCircleOutlined,
  KeyOutlined,
  LockOutlined,
  SafetyCertificateOutlined,
  ThunderboltOutlined,
  UserOutlined,
  WindowsOutlined,
} from '@ant-design/icons';
import { history, useModel } from '@umijs/max';
import { Alert, Button, Card, Divider, Form, Input, Space, Tag, Typography, message } from 'antd';
import React, { useEffect, useState } from 'react';
import { setToken } from '@/services/api';
import {
  beginPasskeyLogin,
  finishPasskeyLogin,
  getBootstrapStatus,
  getCurrentUser,
  loginByPassword,
} from '@/services/auth';
import {
  isWebAuthnSupported,
  prepareRequestOptions,
  serializeAssertionCredential,
} from '@/utils/webauthn';

const LoginPage: React.FC = () => {
  const { initialState, setInitialState } = useModel('@@initialState');
  const [form] = Form.useForm();
  const [loading, setLoading] = useState(false);
  const [passkeyLoading, setPasskeyLoading] = useState(false);
  const [bootstrap, setBootstrap] = useState<API.BootstrapStatus | null>(null);

  useEffect(() => {
    getBootstrapStatus()
      .then((res) => setBootstrap(res))
      .catch(() => {});
  }, []);

  const completeLogin = async (res: API.LoginResult) => {
    setToken(res.token);
    let user = res.user;
    if (!user || !user.permissions) {
      user = await getCurrentUser();
    }
    setInitialState((s) => ({ ...s, currentUser: user }));
    message.success(`欢迎回来，${user.displayName || user.username}`);
    history.push('/dashboard');
  };

  const handleSubmit = async (values: { username: string; password: string }) => {
    setLoading(true);
    try {
      const res = await loginByPassword(values.username.trim(), values.password);
      await completeLogin(res);
    } finally {
      setLoading(false);
    }
  };

  const showBootstrapCard = Boolean(
    bootstrap?.needsPasswordChange ?? bootstrap?.defaultAdminActive,
  );
  const defaultUsername = bootstrap?.defaultUsername || 'admin';
  const defaultPassword = bootstrap?.defaultPasswordHint || bootstrap?.defaultPassword || 'admin123';
  const clientDownloadUrl =
    bootstrap?.latestClientDownloadUrl || '/api/v1/agent/releases/download-latest';

  const handleQuickFillDefault = () => {
    form.setFieldsValue({ username: defaultUsername, password: defaultPassword });
    message.info('已自动填入初始管理员账号与密码，点击登录即可进入系统');
  };

  const handlePasskeyLogin = async () => {
    if (!isWebAuthnSupported()) {
      message.warning('当前浏览器或访问方式不支持 Passkey (WebAuthn)，需 HTTPS 或 localhost 环境');
      return;
    }
    setPasskeyLoading(true);
    try {
      const username = (form.getFieldValue('username') || '').trim() || undefined;
      const beginRes = await beginPasskeyLogin(username);
      const reqOptions = prepareRequestOptions(beginRes.options ?? beginRes);
      const cred = (await navigator.credentials.get(reqOptions)) as PublicKeyCredential | null;
      if (!cred) {
        message.info('已取消 Passkey 验证');
        return;
      }
      const res = await finishPasskeyLogin(
        beginRes.sessionId || '',
        serializeAssertionCredential(cred),
      );
      await completeLogin(res);
    } catch (e: any) {
      if (e?.name !== 'NotAllowedError') {
        message.error(e?.message || 'Passkey 登录失败');
      }
    } finally {
      setPasskeyLoading(false);
    }
  };

  return (
    <div
      style={{
        minHeight: '100vh',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        background:
          'radial-gradient(circle at 18% 18%, #dbeafe 0%, #eff6ff 38%, #f8fafc 74%, #e2e8f0 100%)',
        padding: 24,
      }}
    >
      <Card
        style={{
          width: 452,
          maxWidth: '100%',
          borderRadius: 16,
          boxShadow: '0 22px 54px rgba(15, 23, 42, 0.11)',
          border: '1px solid rgba(148, 163, 184, 0.22)',
        }}
        styles={{ body: { padding: '32px 32px 26px' } }}
      >
        <div style={{ textAlign: 'center', marginBottom: 22 }}>
          <div
            style={{
              width: 56,
              height: 56,
              borderRadius: 14,
              background: 'linear-gradient(135deg, #1677ff 0%, #0ea5e9 100%)',
              display: 'inline-flex',
              alignItems: 'center',
              justifyContent: 'center',
              color: '#fff',
              fontSize: 28,
              boxShadow: '0 10px 24px rgba(22, 119, 255, 0.30)',
              marginBottom: 12,
            }}
          >
            <DesktopOutlined />
          </div>
          <Typography.Title level={3} style={{ margin: '0 0 6px', letterSpacing: -0.3 }}>
            PCManager 管理后台
          </Typography.Title>
          <Space size={6}>
            <Typography.Text type="secondary">企业级电脑运维与数字资产管理平台</Typography.Text>
            {initialState?.versionInfo?.version && (
              <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                {initialState.versionInfo.version}
              </Tag>
            )}
          </Space>
        </div>

        {/* 首次启动智能引导卡片：needsPasswordChange=true 展示，修改密码后永久自动隐藏 */}
        {showBootstrapCard && (
          <Alert
            type="info"
            showIcon
            icon={<InfoCircleOutlined />}
            style={{
              marginBottom: 18,
              borderRadius: 10,
              border: '1px solid #91caff',
              background: '#f0f7ff',
            }}
            message={
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <span style={{ fontWeight: 600 }}>首次启动初始管理员凭据</span>
                <Button
                  type="primary"
                  size="small"
                  icon={<ThunderboltOutlined />}
                  onClick={handleQuickFillDefault}
                >
                  一键填入
                </Button>
              </div>
            }
            description={
              <div style={{ fontSize: 12, marginTop: 4 }}>
                <div>
                  账号：<Typography.Text code>{defaultUsername}</Typography.Text>
                  <span style={{ margin: '0 6px' }}>·</span>
                  密码：<Typography.Text code>{defaultPassword}</Typography.Text>
                </div>
                <div style={{ color: '#64748b', marginTop: 4 }}>
                  安全提示：登录后修改初始密码，本引导卡片将永久隐藏。
                </div>
                {bootstrap?.latestClientDownloadUrl && (
                  <div style={{ marginTop: 6 }}>
                    <a href={clientDownloadUrl} target="_blank" rel="noreferrer">
                      <DownloadOutlined style={{ marginRight: 4 }} />
                      直接下载最新 Windows 客户端安装包
                      {bootstrap.latestClientVersion ? ` (${bootstrap.latestClientVersion})` : ''}
                    </a>
                  </div>
                )}
              </div>
            }
          />
        )}

        <Form form={form} layout="vertical" size="large" onFinish={handleSubmit}>
          <Form.Item
            name="username"
            rules={[{ required: true, message: '请输入管理员账号' }]}
          >
            <Input
              prefix={<UserOutlined style={{ color: '#94a3b8' }} />}
              placeholder="用户名"
              autoComplete="username"
            />
          </Form.Item>

          <Form.Item
            name="password"
            rules={[{ required: true, message: '请输入登录密码' }]}
          >
            <Input.Password
              prefix={<LockOutlined style={{ color: '#94a3b8' }} />}
              placeholder="登录密码"
              autoComplete="current-password"
            />
          </Form.Item>

          <Form.Item style={{ marginBottom: 12 }}>
            <Button type="primary" htmlType="submit" block loading={loading}>
              账号密码登录
            </Button>
          </Form.Item>
        </Form>

        {bootstrap?.passkeyEnabled !== false && (
          <>
            <Divider plain style={{ margin: '12px 0' }}>
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                无密码生物识别认证
              </Typography.Text>
            </Divider>

            <Button
              block
              size="large"
              icon={<KeyOutlined />}
              loading={passkeyLoading}
              onClick={handlePasskeyLogin}
            >
              Passkey 通行密钥一键登录
            </Button>
          </>
        )}

        <div style={{ marginTop: 14, textAlign: 'center' }}>
          <Button
            type="link"
            size="small"
            icon={<WindowsOutlined />}
            href={clientDownloadUrl}
            target="_blank"
          >
            下载最新 Windows PC 客户端 (.exe)
            {bootstrap?.latestClientVersion ? ` ${bootstrap.latestClientVersion}` : ''}
          </Button>
        </div>

        <div
          style={{
            marginTop: 10,
            textAlign: 'center',
            fontSize: 12,
            color: '#94a3b8',
          }}
        >
          <SafetyCertificateOutlined /> 三级 RBAC 鉴权 · 分组 DataScope 行级隔离 · Smux v2 加密隧道
        </div>
      </Card>
    </div>
  );
};

export default LoginPage;
