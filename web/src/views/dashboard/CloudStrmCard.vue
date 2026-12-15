<script setup lang="ts">
import api from '@/api'

interface CloudSummary {
  id: string
  name: string
  play_mode: string
  used_percent: number
  capacity_label: string
  health: string
}

const loading = ref(false)
const clouds = ref<CloudSummary[]>([])
const strmTotal = ref(0)
const pendingLinkedDelete = ref(0)

async function loadCloudSummary() {
  loading.value = true
  try {
    const res = (await api.get('strm/overview')) as any
    if (res?.data) {
      clouds.value = res.data.accounts ?? []
      strmTotal.value = res.data.strm_total ?? 0
      pendingLinkedDelete.value = (res.data.linked_delete ?? []).length
    }
  } catch {
    // 后端未接入共享内核时保持安全默认展示。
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
              <VChip size="x-small" color="success" variant="tonal">{{ c.health }}</VChip>
            </div>
            <VProgressLinear :model-value="c.used_percent" color="primary" height="5" rounded class="my-1" />
            <div class="text-caption text-medium-emphasis">{{ c.capacity_label }} · {{ c.play_mode }}</div>
          </VSheet>
        </VCol>
      </VRow>
      <div v-else class="text-caption text-medium-emphasis">
        暂未接入网盘账号；接入 YoLink 共享内核后将在此实时展示 115 / 移动 / 夸克 / 阿里 302 健康与容量。
      </div>
    </VCardText>
  </VCard>
</template>
