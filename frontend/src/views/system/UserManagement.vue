<template>
  <div class="user-management">
    <header class="section-header">
      <h2>{{ t('system.userManagement.title') }}</h2>
      <p class="section-description">{{ t('system.userManagement.description') }}</p>
    </header>

    <div class="stat-cards">
      <div class="stat-card">
        <span class="stat-card__label">{{ t('system.userManagement.totalUsers') }}</span>
        <span class="stat-card__value">{{ total }}</span>
      </div>
      <div class="stat-card">
        <span class="stat-card__label">{{ t('system.userManagement.normalUsers') }}</span>
        <span class="stat-card__value">{{ normalTotal }}</span>
      </div>
      <div class="stat-card">
        <span class="stat-card__label">{{ t('system.userManagement.adminUsers') }}</span>
        <span class="stat-card__value">{{ adminTotal }}</span>
      </div>
    </div>

    <t-alert theme="info" :message="t('system.userManagement.notice')" class="notice-alert" />

    <div class="toolbar">
      <t-input
        v-model="keyword"
        class="toolbar__search"
        clearable
        :placeholder="t('system.userManagement.searchPlaceholder')"
        @enter="applySearch"
        @clear="applySearch"
      >
        <template #prefix-icon><t-icon name="search" /></template>
      </t-input>
      <t-button variant="outline" @click="applySearch">
        {{ t('system.userManagement.search') }}
      </t-button>
      <t-button variant="text" :loading="loading" @click="loadUsers">
        <template #icon><t-icon name="refresh" /></template>
        {{ t('system.userManagement.refresh') }}
      </t-button>
    </div>

    <section class="users-section">
      <div v-if="loading" class="users-state">
        <t-loading size="small" />
        <span>{{ t('system.userManagement.loading') }}</span>
      </div>
      <div v-else-if="users.length === 0" class="users-state users-state--empty">
        <span>{{ t('system.userManagement.empty') }}</span>
      </div>
      <div v-else class="user-table-wrap">
        <table class="user-table">
          <thead>
            <tr>
              <th>{{ t('system.userManagement.colUser') }}</th>
              <th>{{ t('system.userManagement.colRole') }}</th>
              <th>{{ t('system.userManagement.colUpload') }}</th>
              <th>{{ t('system.userManagement.colDelete') }}</th>
              <th>{{ t('system.userManagement.colCreatedAt') }}</th>
              <th class="user-table__actions-heading">{{ t('system.userManagement.colActions') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="u in users" :key="u.id">
              <td>
                <div class="user-cell">
                  <span class="user-cell__name">{{ u.username || u.email }}</span>
                  <span class="user-cell__email">{{ u.email }}</span>
                </div>
              </td>
              <td>
                <t-tag v-if="u.is_system_admin" theme="warning" variant="light">
                  {{ t('system.userManagement.roleAdmin') }}
                </t-tag>
                <t-tag v-else theme="default" variant="light">
                  {{ t('system.userManagement.roleNormal') }}
                </t-tag>
              </td>
              <td>
                <t-switch
                  :value="u.can_upload"
                  :disabled="u.is_system_admin || busyId === u.id"
                  :title="u.is_system_admin ? t('system.userManagement.adminExempt') : ''"
                  @change="(val: any) => toggleCapability(u, 'can_upload', Boolean(val))"
                />
              </td>
              <td>
                <t-switch
                  :value="u.can_delete"
                  :disabled="u.is_system_admin || busyId === u.id"
                  :title="u.is_system_admin ? t('system.userManagement.adminExempt') : ''"
                  @change="(val: any) => toggleCapability(u, 'can_delete', Boolean(val))"
                />
              </td>
              <td>
                <time class="user-date" :datetime="u.created_at">{{ formatDate(u.created_at) }}</time>
              </td>
              <td>
                <div class="user-table__actions">
                  <t-button
                    v-if="!u.is_system_admin"
                    size="small"
                    variant="text"
                    :disabled="busyId === u.id"
                    @click="openPasswordReset(u)"
                  >
                    {{ t('system.userManagement.resetPassword') }}
                  </t-button>
                  <t-popconfirm
                    v-if="!u.is_system_admin && u.id !== currentUserId"
                    :content="t('system.userManagement.deleteConfirm', { name: u.email })"
                    :confirm-btn="{ content: t('common.delete'), theme: 'danger' }"
                    :cancel-btn="{ content: t('common.cancel') }"
                    placement="bottom-right"
                    @confirm="removeUser(u)"
                  >
                    <t-button
                      size="small"
                      shape="square"
                      variant="text"
                      theme="danger"
                      :disabled="busyId === u.id"
                      :title="t('common.delete')"
                      @click.stop
                    >
                      <t-icon name="delete" />
                    </t-button>
                  </t-popconfirm>
                  <span v-if="u.is_system_admin" class="user-table__locked">
                    {{ t('system.userManagement.adminExempt') }}
                  </span>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <div v-if="total > pageSize" class="pagination-row">
      <t-pagination
        v-model="page"
        :total="total"
        :page-size="pageSize"
        :show-page-size="false"
        size="small"
        @change="loadUsers"
      />
    </div>

    <t-dialog
      v-model:visible="passwordResetVisible"
      :header="t('system.globalSettings.passwordReset.dialogTitle')"
      width="440px"
      placement="center"
      :confirm-btn="{
        content: t('system.globalSettings.passwordReset.confirmBtn'),
        theme: 'danger',
        loading: passwordResetSubmitting,
      }"
      :cancel-btn="{
        content: t('system.globalSettings.confirm.cancelBtn'),
        variant: 'outline',
      }"
      :close-on-overlay-click="!passwordResetSubmitting"
      :close-btn="!passwordResetSubmitting"
      @confirm="submitPasswordReset"
      @close="resetPasswordForm"
    >
      <t-alert
        theme="warning"
        :message="t('system.globalSettings.passwordReset.warning')"
        class="password-reset-warning"
      />
      <t-form
        ref="passwordFormRef"
        :data="passwordForm"
        :rules="passwordRules"
        label-align="top"
      >
        <t-form-item :label="t('system.globalSettings.passwordReset.emailLabel')" name="email">
          <t-input v-model="passwordForm.email" type="email" disabled />
        </t-form-item>
        <t-form-item :label="t('system.globalSettings.passwordReset.newPasswordLabel')" name="newPassword">
          <t-input
            v-model="passwordForm.newPassword"
            type="password"
            autocomplete="new-password"
            :disabled="passwordResetSubmitting"
            :placeholder="t('system.globalSettings.passwordReset.newPasswordPlaceholder')"
          />
        </t-form-item>
        <t-form-item :label="t('system.globalSettings.passwordReset.confirmPasswordLabel')" name="confirmPassword">
          <t-input
            v-model="passwordForm.confirmPassword"
            type="password"
            autocomplete="new-password"
            :disabled="passwordResetSubmitting"
            :placeholder="t('system.globalSettings.passwordReset.confirmPasswordPlaceholder')"
            @enter="submitPasswordReset"
          />
        </t-form-item>
      </t-form>
    </t-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, onMounted, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { MessagePlugin } from 'tdesign-vue-next'
import type { FormInstanceFunctions, FormRule } from 'tdesign-vue-next'
import {
  listManagedUsers,
  deleteManagedUser,
  updateManagedUserCapabilities,
  resetUserPassword,
  type ManagedUser,
} from '@/api/system'
import { useAuthStore } from '@/stores/auth'

const { t, locale } = useI18n()
const authStore = useAuthStore()
const currentUserId = computed(() => authStore.user?.id || '')

const users = ref<ManagedUser[]>([])
const total = ref(0)
const normalTotal = ref(0)
const adminTotal = ref(0)
const page = ref(1)
const pageSize = 20
const keyword = ref('')
const loading = ref(false)
const busyId = ref<string | null>(null)

function formatDate(value: string): string {
  if (!value) return '-'
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleString(locale.value === 'zh-CN' ? 'zh-CN' : 'en-US', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

async function loadUsers() {
  loading.value = true
  try {
    const res = await listManagedUsers({
      keyword: keyword.value.trim() || undefined,
      page: page.value,
      page_size: pageSize,
    })
    const data = res?.data
    users.value = data?.items ?? []
    total.value = data?.total ?? 0
    normalTotal.value = data?.normal_total ?? 0
    adminTotal.value = data?.admin_total ?? 0
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('system.userManagement.loadFailed'))
  } finally {
    loading.value = false
  }
}

function applySearch() {
  page.value = 1
  loadUsers()
}

async function toggleCapability(u: ManagedUser, field: 'can_upload' | 'can_delete', value: boolean) {
  if (u.is_system_admin || busyId.value) return
  const previous = u[field]
  busyId.value = u.id
  // 乐观更新：失败时回滚，避免开关停留在错误状态。
  u[field] = value
  try {
    await updateManagedUserCapabilities(u.id, { [field]: value })
    MessagePlugin.success(t('system.userManagement.capabilitySaved'))
  } catch (err: any) {
    u[field] = previous
    MessagePlugin.error(err?.message || t('system.userManagement.capabilityFailed'))
  } finally {
    busyId.value = null
  }
}

async function removeUser(u: ManagedUser) {
  if (busyId.value) return
  busyId.value = u.id
  try {
    await deleteManagedUser(u.id)
    MessagePlugin.success(t('system.userManagement.deleteSuccess'))
    await loadUsers()
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('system.userManagement.deleteFailed'))
  } finally {
    busyId.value = null
  }
}

// ---- 重置密码（复用后端既有 /system/admin/users/reset-password） ----
const passwordResetVisible = ref(false)
const passwordResetSubmitting = ref(false)
const passwordFormRef = ref<FormInstanceFunctions>()
const passwordForm = reactive({ email: '', newPassword: '', confirmPassword: '' })

const passwordRules: Record<string, FormRule[]> = {
  newPassword: [
    { required: true, message: t('system.globalSettings.passwordReset.validation.passwordRequired'), trigger: 'blur' },
    { min: 8, message: t('system.globalSettings.passwordReset.validation.passwordLength'), trigger: 'blur' },
    { max: 32, message: t('system.globalSettings.passwordReset.validation.passwordLength'), trigger: 'blur' },
    { pattern: /[a-zA-Z]/, message: t('system.globalSettings.passwordReset.validation.passwordLetter'), trigger: 'blur' },
    { pattern: /\d/, message: t('system.globalSettings.passwordReset.validation.passwordNumber'), trigger: 'blur' },
  ],
  confirmPassword: [
    { required: true, message: t('system.globalSettings.passwordReset.validation.confirmRequired'), trigger: 'blur' },
    {
      validator: (value: string) => value === passwordForm.newPassword,
      message: t('system.globalSettings.passwordReset.validation.passwordMismatch'),
      trigger: 'blur',
    },
  ],
}

function resetPasswordForm() {
  passwordForm.newPassword = ''
  passwordForm.confirmPassword = ''
  passwordFormRef.value?.clearValidate?.()
}

async function openPasswordReset(u: ManagedUser) {
  passwordForm.email = u.email
  resetPasswordForm()
  passwordResetVisible.value = true
  await nextTick()
  passwordFormRef.value?.clearValidate?.()
}

async function submitPasswordReset() {
  if (passwordResetSubmitting.value) return
  const valid = await passwordFormRef.value?.validate?.()
  if (valid !== true) return
  passwordResetSubmitting.value = true
  try {
    await resetUserPassword({
      email: passwordForm.email.trim(),
      new_password: passwordForm.newPassword,
    })
    MessagePlugin.success(t('system.globalSettings.passwordReset.success'))
    passwordResetVisible.value = false
  } catch (err: any) {
    MessagePlugin.error(err?.message || t('system.globalSettings.passwordReset.failed'))
  } finally {
    passwordResetSubmitting.value = false
  }
}

onMounted(loadUsers)
</script>

<style scoped>
.section-header {
  margin-bottom: 20px;
}

.section-header h2 {
  margin: 0 0 8px;
  font-size: 20px;
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.section-description {
  margin: 0;
  color: var(--td-text-color-secondary);
  font-size: 14px;
  line-height: 1.5;
}

.stat-cards {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 16px;
}

.stat-card {
  flex: 1 1 140px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 14px 16px;
  border: 1px solid var(--td-component-border);
  border-radius: 10px;
  background: var(--td-bg-color-container);
}

.stat-card__label {
  font-size: 13px;
  color: var(--td-text-color-secondary);
}

.stat-card__value {
  font-size: 24px;
  font-weight: 600;
  color: var(--td-text-color-primary);
}

.notice-alert {
  margin-bottom: 16px;
}

.toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}

.toolbar__search {
  flex: 1 1 220px;
  max-width: 320px;
}

.users-section {
  border: 1px solid var(--td-component-border);
  border-radius: 10px;
  background: var(--td-bg-color-container);
  overflow: hidden;
}

.users-state {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 120px;
  color: var(--td-text-color-secondary);
  font-size: 14px;
}

.user-table-wrap {
  overflow-x: auto;
}

.user-table {
  width: 100%;
  min-width: 720px;
  border-collapse: collapse;
  font-size: 14px;
}

.user-table th,
.user-table td {
  padding: 12px 14px;
  text-align: left;
  border-bottom: 1px solid var(--td-component-border);
  vertical-align: middle;
}

.user-table th {
  font-weight: 500;
  color: var(--td-text-color-secondary);
  background: var(--td-bg-color-secondarycontainer);
  white-space: nowrap;
}

.user-table tbody tr:last-child td {
  border-bottom: none;
}

.user-cell {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.user-cell__name {
  color: var(--td-text-color-primary);
}

.user-cell__email {
  font-size: 12px;
  color: var(--td-text-color-secondary);
}

.user-date {
  color: var(--td-text-color-secondary);
  white-space: nowrap;
}

.user-table__actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.user-table__locked {
  font-size: 12px;
  color: var(--td-text-color-placeholder);
}

.pagination-row {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

.password-reset-warning {
  margin-bottom: 16px;
}
</style>
