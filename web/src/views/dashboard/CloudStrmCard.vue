<script setup lang="ts">
import api from '@/api'

interface CloudSummary {
  id: string
  name: string
  provider: string
  allow_proxy?: boolean
  disabled?: boolean
}

const loading = ref(false)
const clouds = ref<CloudSummary[]>([])
const strmTotal = ref(0)
const pendingLinkedDelete = ref(0)

async function loadCloudSummary() {
  loading.value = true
  try {
    // api.get already unwraps the strict {success, message, data} envelope.
    const data = (await api.get('strm/overview')) as any
    if (data && typeof data === 'object') {
      clouds.value = data.accounts ?? []
      strmTotal.value = data.total_strm ?? data.strm_total ?? 0
      pendingLinkedDelete.value = data.linked_delete_pending ?? 0
    }
  } catch {
    // Keep safe empty state on offline/unauthenticated startup.
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadCloudSummary()
})
</script>

<template>
  <VCard class="h-100">
    <VCardItem>
      <VCardTitle class="d-flex align-center justify-space-between">
        <span>网盘与 302 健康</span>
        <VBtn size="x-small" variant="tonal" to="/strm">管理 STRM</VBtn>
      </VCardTitle>
      <VCardSubtitle>STRM 总数：{{ strmTotal }} · 联动删除待处理：{{ pendingLinkedDelete }}</VCardSubtitle>
    </VCardItem>
    <VCardText>
      <VProgressLinear v-if="loading" indeterminate color="primary" class="mb-3" />
      <VRow v-if="clouds.length > 0" dense>
        <VCol v-for="c in clouds" :key="c.id" cols="12" sm="6">
          <VSheet border rounded class="pa-3">
            <div class="d-flex justify-space-between align-center mb-1">
              <span class="text-body-2 font-weight-medium">{{ c.name }}</span>
              <VChip size="x-small" :color="c.disabled ? 'warning' : 'success'" variant="tonal">
                {{ c.disabled ? '已停用' : '在线' }}
              </VChip>
            </div>
            <div class="text-caption text-medium-emphasis">
              {{ c.provider }} · {{ c.allow_proxy ? '服务器中转' : '302 直连' }}
            </div>
          </VSheet>
        </VCol>
      </VRow>
      <div v-else class="text-caption text-medium-emphasis">
        暂未配置网盘账号；点击右上角「管理 STRM」添加 115 / 移动 / 夸克 / 阿里 账号并创建目录规则。
      </div>
    </VCardText>
  </VCard>
</template>
