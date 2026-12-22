import api from '@/api'
import type { SubscriptionSearchSubmission } from '@/api/types'

/** 立即搜索一条现有订阅。 */
export function searchSubscription(subscriptionId: number): Promise<SubscriptionSearchSubmission> {
  return api.post<SubscriptionSearchSubmission>(`subscribe/search/${subscriptionId}`, undefined, { feedback: 'silent' })
}

/** 重置一条现有订阅，使其重新进入处理状态。 */
export function resetSubscription(subscriptionId: number): Promise<null> {
  return api.post<null>(`subscribe/reset/${subscriptionId}`, undefined, { feedback: 'silent' })
}

/** 立即搜索当前用户可访问的订阅，可选按媒体类型限定范围。 */
export function searchAllSubscriptions(type?: string): Promise<SubscriptionSearchSubmission> {
  return api.post<SubscriptionSearchSubmission>('subscribe/search', undefined, {
    feedback: 'silent',
    ...(type ? { params: { type } } : {}),
  })
}

/** 启动订阅刷新任务，可选按媒体类型限定范围。 */
export function refreshSubscriptions(type?: string): Promise<null> {
  return api.post<null>('subscribe/refresh', undefined, {
    feedback: 'silent',
    ...(type ? { params: { type } } : {}),
  })
}

/** 启动订阅元数据更新任务，可选按媒体类型限定范围。 */
export function refreshSubscriptionMetadata(type?: string): Promise<null> {
  return api.post<null>('subscribe/check', undefined, {
    feedback: 'silent',
    ...(type ? { params: { type } } : {}),
  })
}

/** 管理员当前可以选择的目标账号。 */
export interface SubscriptionOwnerAccount {
  id: number
  name: string
  revision: string
}

/** 查询用于人工核对的有效账号及其当前版本。 */
export function listSubscriptionOwnerAccounts(): Promise<SubscriptionOwnerAccount[]> {
  return api.get('subscribe/ownership/accounts', { feedback: 'silent' })
}
