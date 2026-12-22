/** 渠道成员可授予的业务能力，管理员具有全部能力。 */
export type ChannelScope = 'search' | 'subscribe' | 'download' | 'schedule'
/** 独立渠道角色不等同于网页登录账号角色。 */
export type ChannelRole = 'member' | 'admin'
/** 申请审批与当前启用状态。 */
export type ChannelMemberStatus = 'pending' | 'approved' | 'rejected' | 'disabled'

/** 脱敏的通知实例类型（保留供类型定义与测试夹具兼容）。 */
export interface AuthorizationChannel {
  id: string
  name: string
  channel: string
  enabled: boolean
}

/** 渠道成员快照类型（保留供类型定义与测试夹具兼容）。 */
export interface ChannelMember {
  id: string
  notification_id: string
  channel: string
  source: string
  sender_id: string
  display_name: string
  status: ChannelMemberStatus
  role: ChannelRole
  scopes: ChannelScope[]
  linked_username: string | null
  origin: string
  created_at: number
  updated_at: number
  channel_enabled: boolean
}

export const CHANNEL_SCOPES: ChannelScope[] = ['search', 'subscribe', 'download', 'schedule']
export const DEFAULT_CHANNEL_SCOPES: ChannelScope[] = ['search', 'subscribe', 'download']

/** 移除旧渠道授权键，防止旧页面草稿重新提交已迁移的白名单。 */
export function stripLegacyChannelAuthorization(config: Record<string, unknown>): Record<string, unknown> {
  const result = { ...config }
  for (const key of [
    'TELEGRAM_USERS',
    'TELEGRAM_ADMINS',
    'WECHAT_ADMINS',
    'WECHATCLAWBOT_ADMINS',
    'FEISHU_ADMINS',
    'QQBOT_ADMINS',
    'DISCORD_ADMINS',
    'SLACK_ADMINS',
    'VOCECHAT_ADMINS',
    'SYNOLOGYCHAT_ADMINS',
  ]) {
    delete result[key]
  }
  return result
}
