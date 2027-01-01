import { computed, ref, watch, nextTick } from 'vue'
import { useI18n } from 'vue-i18n'
import { api as agentApi } from '@plugins/agent/web/contracts/client'
import { api as conversationApi } from '@plugins/conversation/web/contracts/client'
import { api as projectsApi } from '@plugins/projects/web/contracts/client'
import { loadCliModels } from '@plugins/agent/web/contracts/cliCatalog'
import type {
  Agent,
  CliCatalogModel,
  CredentialItem,
  ModelConfiguration,
  ModelConnection,
  Conversation,
  ConversationCreateBody,
  ConversationReferenceCandidate,
} from '@/plugins/api/transport/apiTypes'
import type { Space } from '@plugins/projects/web/contracts/client'
import { newClientMessageId } from '../../contracts/clientMessageId'
import { recordDelivery, type Draft, type HomeSubmission } from '../../contracts/sessionDrafts'
import { useAuth } from '@/plugins/api/composables/useAuth'
import { getFeatures } from '@/plugins/api/features'
import { boundModelChoices, configurationCatalog, defaultReasoningEffort, listedEfforts } from './configuredModels'
import { parseModelRoute, boundConfigurationIds } from '@plugins/agent/web/contracts/modelBindings'
import { ensureModelCatalogEvents, modelCatalogRevision } from '@/plugins/api/transport/modelCatalogEvents'
import { conversationPrefs } from '../../contracts/conversationPrefs'
import { isSandboxLimitError, isSharingChanged, conversationErrorText } from '../../contracts/conversationErrors'
import { useProjects } from '@plugins/projects/web/contracts/useProjects'
import { useConversations } from '../../contracts/useConversations'
import { hasReferenceSource } from '../../contracts/referenceSources'
import { toReferenceInput } from '../../contracts/referenceTokens'
import { DEFAULT_AGENT_NAME } from '@plugins/agent/web/contracts/onboardingWizard'
import { firstInstallCompletedAt } from '@plugins/agent/web/contracts/firstInstall'

interface LauncherOptions {
  rememberAgent?: boolean
  /** The dashboard locks each draft separately and can start a new one while an older request runs. */
  isCurrentSubmission?: (request: HomeSubmission) => boolean
}

/** Loads the available agent/model catalog for a new chat. */
export function useConversationLauncher({ rememberAgent = true, isCurrentSubmission }: LauncherOptions = {}) {
  const { t, te, locale } = useI18n()
  const store = useConversations()
  const projects = useProjects()

  const agents = ref<Agent[]>([])
  const configurations = ref<ModelConfiguration[]>([])
  const connections = ref<ModelConnection[]>([])
  const credentials = ref<CredentialItem[]>()
  const cliModels = ref<Record<string, CliCatalogModel[]>>({})
  const cliReady = ref(false)
  const agentName = ref(conversationPrefs.lastAgent())
  const initialModelId = ref('')
  const reasoningEffort = ref('')
  const serviceTier = ref('')
  const loading = ref(false)
  const creating = ref(false)
  const error = ref('')
  const limitOpen = ref(false)
  let hasLoaded = false
  let loadGeneration = 0

  const agent = computed(() => agents.value.find((a) => a.name === agentName.value) ?? null)
  const modelChoices = computed(() =>
    boundModelChoices({
      binding: agent.value?.modelBinding,
      configurations: configurations.value,
      connections: connections.value,
      cliModels: cliModels.value,
      cliReady: cliReady.value,
      credentials: credentials.value,
    }),
  )
  const canStart = computed(() => !!agent.value && !creating.value)

  let restored: HomeSubmission['attempt']
  function restoreAttempt(attempt: HomeSubmission['attempt']) {
    restored = attempt
    if (!attempt) return
    agentName.value = attempt.body.agentName
    initialModelId.value = attempt.modelRoute
    reasoningEffort.value = attempt.body.reasoningEffort ?? ''
    serviceTier.value = attempt.body.serviceTier ?? ''
  }
  function unchanged(attempt: HomeSubmission['attempt']) {
    return (
      attempt &&
      attempt.body.agentName === agentName.value &&
      attempt.modelRoute === initialModelId.value &&
      (attempt.body.reasoningEffort ?? '') === reasoningEffort.value &&
      (attempt.body.serviceTier ?? '') === serviceTier.value
    )
  }

  if (rememberAgent) watch(agentName, (v) => conversationPrefs.setLastAgent(v))
  watch(
    agentName,
    () => {
      initialModelId.value = ''
      reasoningEffort.value = ''
      serviceTier.value = ''
    },
    { flush: 'sync' },
  )
  watch([initialModelId, modelChoices], ([modelId, choices]) => {
    // A catalog can be temporarily empty during remount or refresh.
    if (unchanged(restored)) return
    const selected = modelId ? choices.find((choice) => choice.id === modelId) : choices[0]
    const listed = listedEfforts(selected?.efforts)
    if (selected && !selected.serviceTiers?.includes(serviceTier.value)) serviceTier.value = ''
    if (reasoningEffort.value && !listed.includes(reasoningEffort.value)) {
      const next = defaultReasoningEffort(listed, selected?.defaultEffort)
      reasoningEffort.value = next
      if (next) error.value = t('pages.conversation.modelSelect.effortResetNotice')
    }
  })
  watch(modelChoices, (choices) => {
    const selected = initialModelId.value
    if (!selected) return
    const hit = choices.find((choice) => choice.id === selected)
    if (!hit || hit.unavailable) {
      error.value = t('pages.conversation.modelSelect.unavailableSelection')
    }
  })
  let cliGeneration = 0
  const boundCatalogs = computed(() => {
    const rows = boundConfigurationIds(agent.value?.modelBinding, configurations.value)
      .map((id) => configurations.value.find((row) => row.id === id))
      .filter((row): row is ModelConfiguration => !!row)
    return [...new Map(rows.map((row) => configurationCatalog(row)).map((item) => [item.key, item])).values()]
  })
  watch(
    () => boundCatalogs.value.map((item) => item.key).join('|'),
    async () => {
      const generation = ++cliGeneration
      cliReady.value = false
      const rows = await Promise.all(
        boundCatalogs.value.map(async (item) => [item.key, await loadCliModels(item.backend, item.site)] as const),
      )
      if (generation !== cliGeneration) return
      cliModels.value = Object.fromEntries(rows)
      cliReady.value = true
    },
  )
  ensureModelCatalogEvents()
  watch(modelCatalogRevision, () => {
    if (hasLoaded) void load()
  })
  watch(firstInstallCompletedAt, (completedAt) => {
    if (completedAt && hasLoaded) void load()
  })

  async function load() {
    hasLoaded = true
    const generation = ++loadGeneration
    loading.value = true
    try {
      const [a, configs, services, keys] = await Promise.all([
        agentApi.listAgents(),
        agentApi.listModelConfigurations(),
        agentApi.listModelConnections(),
        Promise.resolve()
          .then(() => agentApi.listCredentials?.())
          .then((value) => value?.items)
          .catch(() => undefined),
        store.refresh(),
      ])
      if (generation !== loadGeneration) return
      agents.value = a
      configurations.value = configs.items
      connections.value = services.items
      if (keys !== undefined) credentials.value = keys
      if (!unchanged(restored) && agentName.value && !a.some((x) => x.name === agentName.value)) agentName.value = ''
      if (!agentName.value) {
        const defaultAgent = a.find((item) => item.name === DEFAULT_AGENT_NAME)
        agentName.value = defaultAgent?.name || (a.length === 1 ? a[0]!.name : '')
      }
    } catch (cause) {
      if (generation === loadGeneration) error.value = String((cause as Error).message || cause)
    } finally {
      if (generation === loadGeneration) loading.value = false
    }
  }

  async function preselect(row: Conversation) {
    if (!agents.value.some((a) => a.name === row.agentName)) return
    agentName.value = row.agentName
    await nextTick()
    const { currentModelId: modelId, currentConfigurationId: configId } = row
    const selected = modelChoices.value.find(
      (model) =>
        (!configId || model.configurationId === configId) && (!modelId || (model.modelId ?? model.id) === modelId),
    )
    if (!selected) return
    initialModelId.value = selected.id
    reasoningEffort.value = row.reasoningEffort || ''
    serviceTier.value = row.serviceTier || ''
  }

  function prepare() {
    if (!agent.value) {
      error.value = t('pages.conversation.home.noAgent')
      return null
    }
    const selected = modelChoices.value.find((choice) => choice.id === initialModelId.value)
    if (initialModelId.value && (!selected || selected.unavailable)) {
      error.value = t('pages.conversation.modelSelect.unavailableSelection')
      return null
    }
    const effective = initialModelId.value ? selected : modelChoices.value[0]
    const listed = listedEfforts(effective?.efforts)
    if (reasoningEffort.value && !listed.includes(reasoningEffort.value)) {
      reasoningEffort.value = defaultReasoningEffort(listed, effective?.defaultEffort)
      error.value = t('pages.conversation.modelSelect.effortResetNotice')
      return null
    }
    if (!reasoningEffort.value) reasoningEffort.value = defaultReasoningEffort(listed, effective?.defaultEffort)
    const route = parseModelRoute(initialModelId.value)
    return {
      agentName: agentName.value,
      ...(initialModelId.value
        ? {
            initialModelId: route.modelId,
            ...(route.configurationId && { initialConfigurationId: route.configurationId }),
          }
        : {}),
      ...(reasoningEffort.value && { reasoningEffort: reasoningEffort.value }),
      ...(serviceTier.value && effective?.serviceTiers?.includes(serviceTier.value)
        ? { serviceTier: serviceTier.value }
        : {}),
    }
  }

  // Keep a create request stable after a lost response. The first turn always
  // has a separate id and delivery receipt, even when the session is new.
  let attempt: HomeSubmission['attempt']
  const { user } = useAuth()
  async function start(
    space: Pick<Space, 'id' | 'projectId' | 'ready'>,
    draft?: Draft,
    title = '',
    submission?: HomeSubmission,
    workspaceMode?: ConversationCreateBody['workspaceMode'],
    parentSessionId?: string,
  ) {
    const isForeground = submission && isCurrentSubmission ? () => isCurrentSubmission(submission) : undefined
    if ((!isForeground && creating.value) || !space.ready) return null
    error.value = ''
    const report = (message: string) => {
      if (isForeground && submission) submission.error = message
      else error.value = message
      return null
    }
    const owner = user.value?.username
    const previous = submission ? submission.attempt : attempt
    const workspace = submission?.workspace
    const expectedShared = draft?.expectedShared ?? (parentSessionId
      ? undefined
      : !!projects.projects.value.find((project) => project.id === space.projectId)?.collaborative)
    async function sharingChanged() {
      if (user.value?.username === owner) {
        report(t('pages.conversation.sharingChanged'))
        await projects.refresh()
      }
      return null
    }
    const placement = {
      ...(expectedShared !== undefined && { expectedShared }),
      ...(workspaceMode && { workspaceMode }),
      ...(parentSessionId && { parentSessionId }),
      projectId: space.projectId,
      spaceId: space.id,
      title: title.trim() || undefined,
    }
    const reuse =
      previous &&
      previous.body.expectedShared === expectedShared &&
      previous.body.workspaceMode === workspaceMode &&
      previous.body.parentSessionId === parentSessionId &&
      unchanged(previous) &&
      previous.body.projectId === placement.projectId &&
      (workspace || previous.body.spaceId === space.id) &&
      previous.body.title === placement.title
    const settings = reuse ? previous.body : prepare()
    if (!settings) return null
    const modelRoute = initialModelId.value
    if (!isForeground) creating.value = true
    try {
      const selected = draft?.tokens.map(token => token.ref).filter(hasReferenceSource) ?? []
      const references = selected.map(toReferenceInput)
      // Pasted references and restored private drafts can bypass the project picker.
      // Check the complete selection before allocating a workspace or a side chat.
      const chats = selected.filter(ref => ref.kind === 'conversation')
      if (expectedShared && chats.length) {
        const result = await getFeatures().reference!.client.launch<ConversationReferenceCandidate>({
          lane: 'conversation', q: '', agent: settings.agentName, repositories: [],
          projectId: space.projectId, targets: chats.map(ref => ref.target),
        })
        if (user.value?.username !== owner) return null
        const invalid = chats.find(ref => !result.items.some(row => row.target === ref.target))
        if (invalid) return report(t('pages.conversation.home.invalidReference', { title: invalid.title || invalid.target }))
      }
      if (workspace) {
        // Retries never allocate another worktree after the chat POST has started.
        if (previous) placement.spaceId = previous.body.spaceId
        else {
          const created = await projectsApi.createSpace(space.projectId, { ...workspace, expectedShared })
          if (user.value?.username !== owner) return null
          projects.save(created)
          if (!created.ready || created.removalPending) {
            if (!isForeground || isForeground()) {
              projects.manager.value = { kind: 'inspect', projectId: created.projectId, spaceId: created.id }
            }
            return report(t('projects.notReady'))
          }
          placement.spaceId = created.id
        }
      }
      const request = reuse
        ? previous
        : { body: { ...settings, ...placement, requestId: newClientMessageId() }, modelRoute }
      if (submission) submission.attempt = request
      else attempt = request
      const row = await conversationApi.createConversation(request.body)
      attempt = undefined
      if (user.value?.username !== owner) return null
      // Also protect the draft if an older server ignored the precondition.
      if (expectedShared !== undefined && !!row.shared !== expectedShared) return await sharingChanged()
      store.upsert(row)
      if (draft && (draft.text.trim() || draft.images.length || references.length)) {
        const clientMessageId = submission?.id ?? newClientMessageId()
        try {
          const receipt = await conversationApi.sendConversationTurn(row.id, {
            clientMessageId,
            text: draft.text,
            images: draft.images,
            references,
          })
          if (submission) submission.userMsgId = receipt?.userMsgId
        } catch (e) {
          if (user.value?.username !== owner) return null
          const code = Number((e as { status?: number })?.status)
          recordDelivery(row.id, {
            id: clientMessageId,
            draft,
            error: conversationErrorText(e, t, te, locale.value),
            unknown: !(code >= 400 && code < 500),
          })
        }
      }
      return user.value?.username === owner ? row : null
    } catch (e) {
      if (isSharingChanged(e)) return await sharingChanged()
      if (isSandboxLimitError(e)) {
        if (!isForeground || isForeground()) limitOpen.value = true
        void store.refresh()
        return isForeground ? report(t('pages.conversation.limitTitle')) : null
      }
      return report(conversationErrorText(e, t, te, locale.value))
    } finally {
      if (!isForeground) creating.value = false
    }
  }

  return {
    agents,
    agentName,
    initialModelId,
    reasoningEffort,
    serviceTier,
    modelChoices,
    agent,
    loading,
    creating,
    error,
    limitOpen,
    canStart,
    load,
    prepare,
    preselect,
    restoreAttempt,
    start,
  }
}
