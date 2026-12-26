import { history } from '@umijs/max';
import type { RunTimeLayoutConfig } from '@umijs/max';
import { Alert, ConfigProvider } from 'antd';
import zhCN from 'antd/locale/zh_CN';
import React from 'react';
import RightContent from './components/RightContent';
import { clearToken, getToken } from './services/api';
import { getCurrentUser } from './services/auth';
import { getSystemVersion } from './services/system';

const LOGIN_PATH = '/user/login';

export interface InitialState {
  currentUser?: API.CurrentUser;
  versionInfo?: API.VersionInfo;
  fetchUserInfo?: () => Promise<API.CurrentUser | undefined>;
}

export async function getInitialState(): Promise<InitialState> {
  const fetchUserInfo = async () => {
    try {
      return await getCurrentUser(true);
    } catch {
      return undefined;
    }
  };

  let versionInfo: API.VersionInfo | undefined;
  try {
    versionInfo = await getSystemVersion(true);
  } catch {
    versionInfo = { version: 'v1.0.0' };
  }

  const token = getToken();
  if (!token) {
    if (window.location.pathname !== LOGIN_PATH && window.location.pathname !== '/login') {
      history.push(LOGIN_PATH);
    }
    return { versionInfo, fetchUserInfo };
  }

  const currentUser = await fetchUserInfo();
  if (!currentUser) {
    clearToken();
    if (window.location.pathname !== LOGIN_PATH && window.location.pathname !== '/login') {
      history.push(LOGIN_PATH);
    }
    return { versionInfo, fetchUserInfo };
  }

  return {
    currentUser,
    versionInfo,
    fetchUserInfo,
  };
}

export const layout: RunTimeLayoutConfig = ({ initialState }) => {
  return {
    title: 'PCManager',
    logo: (
      <svg viewBox="0 0 36 36" width="28" height="28" fill="none">
        <defs>
          <linearGradient id="pcmLogoGrad" x1="0" y1="0" x2="36" y2="36">
            <stop offset="0%" stopColor="#1677ff" />
            <stop offset="100%" stopColor="#0ea5e9" />
          </linearGradient>
        </defs>
        <rect width="36" height="36" rx="9" fill="url(#pcmLogoGrad)" />
        <rect x="7" y="8" width="22" height="15" rx="2.5" stroke="#fff" strokeWidth="2.1" />
        <line x1="14" y1="27.5" x2="22" y2="27.5" stroke="#fff" strokeWidth="2.2" strokeLinecap="round" />
        <line x1="18" y1="23" x2="18" y2="27.5" stroke="#fff" strokeWidth="2.1" />
        <circle cx="12" cy="13.5" r="1.5" fill="#7dd3fc" />
        <line x1="16" y1="13.5" x2="24" y2="13.5" stroke="#fff" strokeWidth="1.6" strokeLinecap="round" />
        <line x1="12" y1="18" x2="22" y2="18" stroke="#bae6fd" strokeWidth="1.5" strokeLinecap="round" />
      </svg>
    ),
    layout: 'mix',
    splitMenus: false,
    fixedHeader: true,
    fixSiderbar: true,
    siderWidth: 226,
    contentWidth: 'Fluid',
    colorPrimary: '#1677ff',
    rightContentRender: () => <RightContent />,
    token: {
      header: {
        colorBgHeader: '#ffffff',
        heightLayoutHeader: 52,
      },
      sider: {
        colorMenuBackground: '#ffffff',
        colorTextMenuSelected: '#1677ff',
        colorBgMenuItemSelected: '#e6f4ff',
      },
      pageContainer: {
        paddingBlockPageContainerContent: 16,
        paddingInlinePageContainerContent: 20,
      },
    },
    onPageChange: () => {
      if (
        !getToken() &&
        window.location.pathname !== LOGIN_PATH &&
        window.location.pathname !== '/login'
      ) {
        history.push(LOGIN_PATH);
      }
    },
    childrenRender: (children) => {
      const user = initialState?.currentUser;
      const showDefaultPwdWarning =
        window.location.pathname !== LOGIN_PATH &&
        Boolean(user?.mustChangePassword || user?.needsPasswordChange);
      return (
        <>
          {showDefaultPwdWarning && (
            <Alert
              banner
              closable
              type="warning"
              showIcon
              message="安全提醒：当前管理员账号仍在使用初始密码（admin123），请点击右上角头像菜单「修改登录密码」及时修改（改密后登录页初始凭据引导卡片将自动永久隐藏）。"
            />
          )}
          {children}
        </>
      );
    },
    footerRender: () => (
      <div
        style={{
          textAlign: 'center',
          padding: '10px 0 14px',
          color: 'rgba(15, 23, 42, 0.45)',
          fontSize: 12,
        }}
      >
        PCManager 企业级电脑运维与数字资产管理平台
        {initialState?.versionInfo?.version ? ` · ${initialState.versionInfo.version}` : ''}
      </div>
    ),
  };
};

export function rootContainer(container: React.ReactElement) {
  return <ConfigProvider locale={zhCN}>{container}</ConfigProvider>;
}
