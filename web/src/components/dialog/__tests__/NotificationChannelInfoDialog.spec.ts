import NotificationChannelInfoDialog from '@/components/dialog/NotificationChannelInfoDialog.vue'
import { fireEvent, screen } from '@testing-library/vue'
import userEvent from '@testing-library/user-event'
import { renderWithProviders } from '@tests/support/render'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  toastError: vi.fn(),
  toastSuccess: vi.fn(),
}))

vi.mock('vue-toastification', () => ({
  useToast: () => ({ error: mocks.toastError, success: mocks.toastSuccess }),
}))

describe('NotificationChannelInfoDialog', () => {
  beforeEach(() => {
    mocks.toastError.mockReset()
    mocks.toastSuccess.mockReset()
    /** 提供不触发真实推送注册的浏览器能力标记。 */
    class PushManagerStub {}
    vi.stubGlobal('PushManager', PushManagerStub)
    vi.stubGlobal('navigator', { serviceWorker: {} })
    vi.stubGlobal('Notification', {
      permission: 'default' as NotificationPermission,
      requestPermission: vi.fn(),
    })
  })

  it('渠道白名单已移入公共授权，保存旧草稿时保留投递配置并清除授权键', async () => {
    const onChange = vi.fn()
    const notification = {
      id: 'telegram-test',
      name: '家庭机器人',
      type: 'telegram',
      enabled: true,
      config: {
        TELEGRAM_USERS: 'member',
        TELEGRAM_ADMINS: 'admin',
        TELEGRAM_CHAT_ID: '-100-delivery',
        TELEGRAM_TOPIC_ID: 7,
      },
    }
    await renderWithProviders(NotificationChannelInfoDialog, {
      props: { modelValue: true, notification, notifications: [notification], onChange },
      global: { stubs: { VDialogCloseBtn: true } },
    })
    expect(screen.queryByLabelText('管理员')).not.toBeInTheDocument()
    expect(screen.queryByText('用户和管理员权限请在用户管理 → 渠道授权中设置。')).not.toBeInTheDocument()
    await fireEvent.click(screen.getByRole('button', { name: '确认' }))
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ config: { TELEGRAM_CHAT_ID: '-100-delivery', TELEGRAM_TOPIC_ID: 7 } }),
      'telegram-test',
    )
    expect(notification.config.TELEGRAM_ADMINS).toBe('admin')
  })

  it('空渠道名校验使用已存在的本地化消息', async () => {
    const onChange = vi.fn()
    const notification = {
      id: 'telegram-empty',
      name: '   ',
      type: 'telegram',
      enabled: true,
      config: {},
    }
    await renderWithProviders(NotificationChannelInfoDialog, {
      props: { modelValue: true, notification, notifications: [notification], onChange },
      global: { stubs: { VDialogCloseBtn: true } },
    })
    await fireEvent.click(screen.getByRole('button', { name: '确认' }))
    expect(mocks.toastError).toHaveBeenCalledWith('请输入名称')
    expect(onChange).not.toHaveBeenCalled()
  })

  it('按渠道保存 Telegram 话题 ID', async () => {
    const notification = {
      id: 'telegram-channel',
      name: '订阅通知',
      type: 'telegram',
      enabled: true,
      config: { TELEGRAM_TOKEN: 'token', TELEGRAM_CHAT_ID: '-1001' },
    }
    const result = await renderWithProviders(NotificationChannelInfoDialog, {
      props: { modelValue: true, notification, notifications: [notification] },
      global: { stubs: { VDialogCloseBtn: true } },
    })

    await fireEvent.update(await screen.findByLabelText('话题 ID'), '1525')
    await fireEvent.click(screen.getByRole('button', { name: '确认' }))

    expect(result.emitted().change).toEqual([
      [
        expect.objectContaining({
          config: expect.objectContaining({ TELEGRAM_CHAT_ID: '-1001', TELEGRAM_TOPIC_ID: '1525' }),
        }),
        'telegram-channel',
      ],
    ])
  })

  it('新建 Telegram 连接仍可在 Bot Token 中手输、粘贴并保存草稿', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    const notification = { id: 'draft', name: 'Telegram 1', type: 'telegram', enabled: false, config: {} }
    await renderWithProviders(NotificationChannelInfoDialog, {
      props: { modelValue: true, connectionOnly: true, notification, notifications: [], onChange },
    })
    const token = await screen.findByLabelText('Bot Token')
    expect(token).not.toHaveAttribute('readonly')
    await user.type(token, '12345')
    await user.paste(':draft-token')
    await user.click(screen.getByRole('button', { name: '确认' }))
    expect(onChange).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ config: { TELEGRAM_TOKEN: '12345:draft-token' } }),
      'draft',
    )
  })

  it.each([
    {
      provider: 'wechat',
      config: { WECHAT_MODE: 'app' },
      fields: ['WECHAT_TOKEN'],
      locked: ['应用 Secret'],
      editable: ['Token'],
    },
    {
      provider: 'wechat',
      config: { WECHAT_MODE: 'bot' },
      fields: ['WECHAT_BOT_SECRET'],
      locked: ['机器人 BotID'],
      editable: ['机器人 Secret'],
    },
    {
      provider: 'wechatclawbot',
      config: {},
      fields: ['WECHATCLAWBOT_POLL_TIMEOUT'],
      locked: ['iLink 地址'],
      editable: ['轮询超时（秒）'],
    },
    { provider: 'feishu', config: {}, fields: ['FEISHU_APP_SECRET'], locked: ['App ID'], editable: ['App Secret'] },
    { provider: 'telegram', config: {}, fields: [], locked: ['Bot Token', '代理API地址'], editable: [] },
    {
      provider: 'slack',
      config: {},
      fields: [],
      locked: ['Slack Bot User OAuth Token', 'Slack App-Level Token'],
      editable: [],
    },
    { provider: 'discord', config: {}, fields: [], locked: ['Bot Token'], editable: [] },
    {
      provider: 'synologychat',
      config: {},
      fields: ['SYNOLOGYCHAT_WEBHOOK'],
      locked: ['令牌'],
      editable: ['机器人传入URL'],
    },
    {
      provider: 'dingtalk',
      config: {},
      fields: ['DINGTALK_WEBHOOK', 'DINGTALK_SECRET'],
      locked: [],
      editable: ['自定义机器人 Webhook', '加签密钥'],
    },
    { provider: 'vocechat', config: {}, fields: [], locked: ['地址', '机器人密钥'], editable: [] },
    { provider: 'qqbot', config: {}, fields: ['QQ_APP_SECRET'], locked: ['AppID'], editable: ['AppSecret'] },
    {
      provider: 'apppush',
      config: {},
      fields: ['PUSH_SERVER_URL', 'PUSH_RELAY_KEY'],
      locked: [],
      editable: ['消息中心地址（可选）'],
    },
    { provider: 'webpush', config: {}, fields: [], locked: [], editable: [] },
  ])('$provider 的身份字段明确禁用，可编辑字段仍能填写，保存期间禁止修改', async scenario => {
    const notification = { id: 'saved', name: '渠道', type: scenario.provider, enabled: false, config: scenario.config }
    const view = await renderWithProviders(NotificationChannelInfoDialog, {
      props: {
        modelValue: true,
        connectionOnly: true,
        notification,
        notifications: [notification],
        editableConnectionFields: scenario.fields,
      },
    })
    for (const label of scenario.locked) {
      expect(await screen.findByLabelText(label)).toBeDisabled()
    }
    for (const label of scenario.editable) {
      const field = await screen.findByLabelText(label)
      expect(field).not.toBeDisabled()
      const value = field.getAttribute('type') === 'number' ? 30 : 'replacement'
      await fireEvent.update(field, String(value))
      expect(field).toHaveValue(value)
    }
    await view.rerender({ saving: true })
    for (const label of scenario.editable) {
      expect(screen.getByLabelText(label)).toBeDisabled()
    }
  })

  it('已保存连接未回显的密钥字段展示已配置占位与说明，未配置字段保持空白', async () => {
    const notification = {
      id: 'wechat-proxy',
      name: '其他',
      type: 'wechat',
      enabled: true,
      config: {
        WECHAT_MODE: 'app',
        WECHAT_CORPID: 'ww123',
        WECHAT_APP_ID: '1000010',
        WECHAT_PROXY: 'https://wx.example.test:7777',
      },
    }
    await renderWithProviders(NotificationChannelInfoDialog, {
      props: {
        modelValue: true,
        connectionOnly: true,
        notification,
        notifications: [notification],
        editableConnectionFields: ['WECHAT_TOKEN', 'WECHAT_ENCODING_AESKEY'],
        configuredConnectionFields: ['WECHAT_APP_SECRET', 'WECHAT_ENCODING_AESKEY'],
      },
    })

    expect(await screen.findByText('已保存的密钥出于安全原因不回显；可编辑密钥留空将保留原值。')).toBeVisible()
    const token = screen.getByLabelText('Token')
    const aesKey = screen.getByLabelText('EncodingAESKey')
    const appSecret = screen.getByLabelText('应用 Secret')

    expect(token).not.toBeDisabled()
    expect(token).not.toHaveAttribute('placeholder')
    expect(aesKey).not.toBeDisabled()
    expect(aesKey).toHaveAttribute('placeholder', '已配置，留空不变')
    expect(aesKey).toHaveValue('')
    expect(appSecret).toBeDisabled()
    expect(appSecret).toHaveAttribute('placeholder', '已配置（不回显）')
    expect(appSecret).toHaveValue('')
  })

  it('AppPush 已保存手工中转密钥时自动展开手工配置并隐藏自动轮换入口', async () => {
    const notification = {
      id: 'app-saved-manual',
      name: '旧手机通知',
      type: 'apppush',
      enabled: true,
      config: { PUSH_SERVER_URL: 'https://relay.test' },
    }
    await renderWithProviders(NotificationChannelInfoDialog, {
      props: {
        modelValue: true,
        connectionOnly: true,
        notification,
        notifications: [notification],
        editableConnectionFields: ['PUSH_SERVER_URL', 'PUSH_RELAY_KEY'],
        configuredConnectionFields: ['PUSH_RELAY_KEY'],
      },
    })

    const relayKey = await screen.findByLabelText('实例中转密钥')
    expect(relayKey).toHaveAttribute('placeholder', '已配置，留空不变')
    expect(relayKey).toHaveValue('')
    expect(screen.queryByRole('button', { name: '轮换接入凭据' })).not.toBeInTheDocument()
  })
})
