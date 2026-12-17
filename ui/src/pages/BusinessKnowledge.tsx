import { useEffect, useMemo, useState } from 'preact/hooks';
import { apiFetch, apiFetchRaw, errorMessage } from '../hooks/useApi';
import { useI18n } from '../i18n/provider';
import { buttonClass, INPUT_CLASS } from '../components/ui';

type Service = { name: string; driver: string; schema: string; is_active: boolean };
type Target = { schema_name: string; object_type: 'table' | 'view' | 'column'; object_name: string; column_name?: string; role: string };
type ExchangeItem = {
  key: string; kind: 'A' | 'B' | 'C' | 'D' | 'E'; locale: string; title: string; description: string;
  aliases?: string[]; targets: Target[]; sensitivity: 'public' | 'internal' | 'restricted';
  source: { type: string; label?: string; reference?: string }; payload_schema_version: '1.0.0'; payload: Record<string, unknown>;
  valid_from?: string; valid_to?: string;
};
type KnowledgeRecord = ExchangeItem & {
  id: number; revision: number; review_status: 'needs_review' | 'verified' | 'revoked';
  reviewer_admin_id?: number; reviewed_at?: string; review_note?: string; state: 'current' | 'stale' | 'retired'; exposure: string;
};
type PageResponse = { items: KnowledgeRecord[]; total: number; limit: number; offset: number; has_more: boolean };
type ImportPreview = { plan_token: string; file_sha256: string; expires_in_seconds: number; counts: Record<string, number>; items: { key: string; kind: string; title: string; action: string; sensitivity: string; existing_sensitivity?: string; changed_fields?: string[]; duplicate_candidates?: { id?: number; key: string; state?: string }[]; targets: Target[]; existing_id?: number; expected_revision?: number }[] };
type ReviewPreview = { plan_token: string; action: string; count: number; items: { id: number; key: string; kind: string; revision: number; review_status: string }[] };

const base = (service: string) => `/api/v1/system/knowledge/service/${encodeURIComponent(service)}`;
const knowledgeKinds: ExchangeItem['kind'][] = ['A', 'B', 'C', 'D', 'E'];
const knowledgeArtifactTypes = ['verified_sql', 'query_template', 'statistical_definition', 'business_term', 'special_rule', 'common_error'];

function emptyItem(kind: ExchangeItem['kind']): ExchangeItem {
  const payloads: Record<ExchangeItem['kind'], Record<string, unknown>> = {
    A: { system_name: '', chinese_name: '', purpose: '', scope: '', naming_rules: [], query_cautions: [] },
    B: { object_type: 'table', chinese_name: '', purpose: '', grain: '', category: '', common_filters: [], recommendation: 'normal' },
    C: { chinese_name: '', meaning: '', unit: '', enum_status_dictionary: [], encoding_rule: '', time_semantics: '' },
    D: { relationship_type: 'logical_foreign_key', origin: 'manual', cardinality: 'unknown', join_keys: [], required_filters: [], relation_description: '' },
    E: { artifact_type: 'business_term', terms: [] },
  };
  return { key: '', kind, locale: 'zh-CN', title: '', description: '', aliases: [], targets: [], sensitivity: kind === 'E' ? 'restricted' : 'internal', source: { type: 'manual' }, payload_schema_version: '1.0.0', payload: payloads[kind] };
}

function asExchange(record: KnowledgeRecord): ExchangeItem {
  return {
    key: record.key, kind: record.kind, locale: record.locale, title: record.title, description: record.description,
    aliases: record.aliases || [], targets: record.targets || [], sensitivity: record.sensitivity, source: record.source,
    payload_schema_version: record.payload_schema_version, payload: record.payload,
    ...(record.valid_from ? { valid_from: record.valid_from } : {}), ...(record.valid_to ? { valid_to: record.valid_to } : {}),
  };
}

export function BusinessKnowledge() {
  const { t } = useI18n();
  const kindName = (kind: string) => knowledgeKinds.includes(kind as ExchangeItem['kind'])
    ? t(`knowledge.kindName.${kind}`)
    : t('knowledge.unknownKind');
  const artifactTypeName = (value: unknown) => typeof value === 'string' && knowledgeArtifactTypes.includes(value)
    ? t(`knowledge.artifactType.${value}`)
    : t('knowledge.unknownArtifactType');
  const reviewActionName = (action: string) => action === 'approve'
    ? t('knowledge.reviewActionApprove')
    : action === 'revoke' ? t('knowledge.reviewActionRevoke') : t('knowledge.unknownAction');
  const importActionName = (action: string) => {
    switch (action) {
      case 'create': return t('knowledge.importActionCreate');
      case 'update': return t('knowledge.importActionUpdate');
      case 'unchanged': return t('knowledge.importActionUnchanged');
      default: return t('knowledge.unknownAction');
    }
  };
  const sensitivityName = (sensitivity: string) => {
    switch (sensitivity) {
      case 'public': return t('knowledge.sensitivityPublic');
      case 'internal': return t('knowledge.sensitivityInternal');
      case 'restricted': return t('knowledge.sensitivityRestricted');
      default: return t('knowledge.unknownSensitivity');
    }
  };
  const [services, setServices] = useState<Service[]>([]);
  const [service, setService] = useState('');
  const [items, setItems] = useState<KnowledgeRecord[]>([]);
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [kind, setKind] = useState('');
  const [reviewStatus, setReviewStatus] = useState('');
  const [state, setState] = useState('current');
  const [target, setTarget] = useState('');
  const [query, setQuery] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [selected, setSelected] = useState<number[]>([]);
  const [editing, setEditing] = useState<KnowledgeRecord | null>(null);
  const [editorOpen, setEditorOpen] = useState(false);
  const [newKind, setNewKind] = useState<ExchangeItem['kind']>('A');
  const [editor, setEditor] = useState('');
  const [approveOnSave, setApproveOnSave] = useState(false);
  const [reviewNote, setReviewNote] = useState('');
  const [importFile, setImportFile] = useState<File | null>(null);
  const [importPreview, setImportPreview] = useState<ImportPreview | null>(null);
  const [importPreviewOffset, setImportPreviewOffset] = useState(0);
  const [importDetail, setImportDetail] = useState<{ key: string; item: ExchangeItem } | null>(null);
  const [importDetailBusy, setImportDetailBusy] = useState(false);
  const [approveImport, setApproveImport] = useState(false);
  const [reviewPreview, setReviewPreview] = useState<ReviewPreview | null>(null);
  const [driftItems, setDriftItems] = useState<{ id: number; key: string; reason: string }[]>([]);
  const editorItem = useMemo<Partial<ExchangeItem> | null>(() => {
    try { return JSON.parse(editor) as Partial<ExchangeItem>; } catch { return null; }
  }, [editor]);
  const editorKind = editorItem?.kind || editing?.kind || newKind;

  useEffect(() => {
    apiFetch<{ resource?: Service[] }>('/api/v1/system/service')
      .then((result) => {
        const list = result.resource || [];
        setServices(list);
        setService((current) => current || list[0]?.name || '');
      })
      .catch((err) => setError(errorMessage(err)));
  }, []);

  async function load(nextOffset = 0) {
    if (!service) return;
    setBusy(true); setError(''); setNotice('');
    try {
      const params = new URLSearchParams({ limit: '50', offset: String(nextOffset) });
      if (kind) params.set('kind', kind);
      if (reviewStatus) params.set('review_status', reviewStatus);
      if (state) params.set('state', state);
      if (target.trim()) params.set('target', target.trim());
      if (query.trim()) params.set('q', query.trim());
      const page = await apiFetch<PageResponse>(`${base(service)}/items?${params}`);
      setItems(page.items || []); setTotal(page.total || 0); setOffset(page.offset || 0); setSelected([]);
    } catch (err) { setError(errorMessage(err, t('knowledge.loadFailed'))); }
    finally { setBusy(false); }
  }

  useEffect(() => { setItems([]); setOffset(0); if (service) void load(0); }, [service, kind, reviewStatus, state, target]);

  const currentFilterScope = useMemo(() => ({
    ...(kind ? { kind } : {}), ...(state ? { state } : {}), ...(reviewStatus ? { review_status: reviewStatus } : {}), ...(target.trim() ? { target_object: target.trim() } : {}), ...(query.trim() ? { q: query.trim() } : {}),
  }), [kind, state, reviewStatus, target, query]);

  function openCreate() {
    setEditing(null); setEditorOpen(true); setNewKind('A'); setEditor(JSON.stringify(emptyItem('A'), null, 2)); setApproveOnSave(false); setReviewNote('');
  }
  function openEdit(item: KnowledgeRecord) {
    setEditing(item); setEditorOpen(true); setEditor(JSON.stringify(asExchange(item), null, 2)); setApproveOnSave(false); setReviewNote(item.review_note || '');
  }
  function closeEditor() { setEditorOpen(false); setEditing(null); setEditor(''); }
  function setEditorKind(value: string) {
    const next = value as ExchangeItem['kind']; setNewKind(next); setEditor(JSON.stringify(emptyItem(next), null, 2));
  }

  async function saveItem(event: Event) {
    event.preventDefault(); if (!service) return;
    let item: ExchangeItem;
    try { item = JSON.parse(editor) as ExchangeItem; } catch { setError(t('knowledge.invalidJson')); return; }
    setBusy(true); setError(''); setNotice('');
    try {
      const body = { item, ...(editing ? { revision: editing.revision } : {}), approve: approveOnSave, review_note: reviewNote };
      await apiFetch(`${base(service)}/items${editing ? `/${editing.id}` : ''}`, { method: editing ? 'PUT' : 'POST', body });
      closeEditor(); await load(offset); setNotice(approveOnSave ? t('knowledge.savedApproved') : t('knowledge.savedNeedsReview'));
    } catch (err) { setError(errorMessage(err, t('knowledge.saveFailed'))); }
    finally { setBusy(false); }
  }

  async function deleteItem(item: KnowledgeRecord) {
    if (!window.confirm(t('knowledge.deleteConfirm', { title: item.title }))) return;
    setBusy(true); setError('');
    try { await apiFetch(`${base(service)}/items/${item.id}?revision=${item.revision}`, { method: 'DELETE' }); setNotice(t('knowledge.deleted')); await load(offset); }
    catch (err) { setError(errorMessage(err, t('knowledge.deleteFailed'))); }
    finally { setBusy(false); }
  }

  function toggleSelected(id: number) { setSelected((current) => current.includes(id) ? current.filter((value) => value !== id) : [...current, id]); }
  function togglePage() { setSelected((current) => current.length === items.length ? [] : items.map((item) => item.id)); }

  async function previewReview(action: 'approve' | 'revoke') {
    setBusy(true); setError(''); setReviewPreview(null);
    try {
      const scope = selected.length ? { ids: selected } : currentFilterScope;
      if (!selected.length && Object.keys(scope).length === 0) { setError(t('knowledge.explicitReviewScope')); return; }
      const preview = await apiFetch<ReviewPreview>(`${base(service)}/review/preview`, { method: 'POST', body: { action, ...scope } });
      setReviewPreview(preview);
    } catch (err) { setError(errorMessage(err, t('knowledge.reviewPreviewFailed'))); }
    finally { setBusy(false); }
  }

  async function applyReview() {
    if (!reviewPreview) return; setBusy(true); setError('');
    try { await apiFetch(`${base(service)}/review`, { method: 'POST', body: { plan_token: reviewPreview.plan_token } }); setReviewPreview(null); await load(offset); setNotice(t('knowledge.reviewApplied', { count: reviewPreview.count })); }
    catch (err) { setError(errorMessage(err, t('knowledge.reviewFailed'))); }
    finally { setBusy(false); }
  }

  async function previewImport() {
    if (!importFile || !service) return;
    if (importFile.size > 32 * 1024 * 1024) { setError(t('knowledge.importTooLarge')); return; }
    setBusy(true); setError(''); setImportPreview(null);
    try { setImportPreview(await apiFetchRaw<ImportPreview>(`${base(service)}/imports/validate`, importFile)); setImportPreviewOffset(0); setImportDetail(null); }
    catch (err) { setError(errorMessage(err, t('knowledge.importPreviewFailed'))); }
    finally { setBusy(false); }
  }

  async function toggleImportDetail(item: ImportPreview['items'][number]) {
    const detailKey = `${item.key}\u0000${item.kind}`;
    if (importDetail?.key === detailKey) { setImportDetail(null); return; }
    if (!importFile) return;
    setImportDetailBusy(true); setError('');
    try {
      const file = JSON.parse(await importFile.text()) as { items?: ExchangeItem[] };
      const match = file.items?.find((candidate) => candidate.key === item.key && candidate.kind === item.kind);
      if (!match) throw new Error(t('knowledge.importDetailMissing'));
      setImportDetail({ key: detailKey, item: match });
    } catch (err) { setError(errorMessage(err, t('knowledge.importDetailFailed'))); }
    finally { setImportDetailBusy(false); }
  }

  async function applyImport() {
    if (!importPreview) return; setBusy(true); setError('');
    try {
      await apiFetch(`${base(service)}/imports`, { method: 'POST', body: { plan_token: importPreview.plan_token, file_sha256: importPreview.file_sha256, approve: approveImport, review_note: reviewNote } });
      setImportPreview(null); setImportFile(null); setImportDetail(null); setApproveImport(false); await load(0); setNotice(approveImport ? t('knowledge.importedApproved') : t('knowledge.importedNeedsReview'));
    } catch (err) { setError(errorMessage(err, t('knowledge.importFailed'))); }
    finally { setBusy(false); }
  }

  async function exportItems() {
    if (!service) return; setBusy(true); setError('');
    try {
      const result = await apiFetch(`${base(service)}/export?include_retired=false`);
      const blob = new Blob([JSON.stringify(result, null, 2)], { type: 'application/json' });
      const url = URL.createObjectURL(blob); const link = document.createElement('a'); link.href = url; link.download = `faucet-business-knowledge-${service}-1.0.0.json`; link.click(); URL.revokeObjectURL(url);
    } catch (err) { setError(errorMessage(err, t('knowledge.exportFailed'))); }
    finally { setBusy(false); }
  }

  async function scanDrift() {
    setBusy(true); setError('');
    try { const result = await apiFetch<{ items: { id: number; key: string; reason: string }[]; stale_count: number; truncated: boolean }>(`${base(service)}/drift-scan`, { method: 'POST', body: {} }); setDriftItems(result.items || []); await load(offset); setNotice(t('knowledge.driftDone', { count: result.stale_count || 0 }) + (result.truncated ? ` ${t('knowledge.driftTruncated')}` : '')); }
    catch (err) { setError(errorMessage(err, t('knowledge.driftFailed'))); }
    finally { setBusy(false); }
  }

  return (
    <div class="flex flex-col gap-6">
      <header class="flex flex-wrap items-start justify-between gap-3">
        <div><h1 class="text-2xl font-semibold text-fg">{t('knowledge.title')}</h1><p class="mt-1 text-sm text-fg-muted">{t('knowledge.description')}</p></div>
        <div class="flex flex-wrap gap-2">
          <button class={buttonClass('secondary')} type="button" disabled={busy || !service} onClick={exportItems}>{t('knowledge.export')}</button>
          <button class={buttonClass('secondary')} type="button" disabled={busy || !service} onClick={scanDrift}>{t('knowledge.scanDrift')}</button>
          <button class={buttonClass('primary')} type="button" disabled={busy || !service} onClick={openCreate}>{t('knowledge.add')}</button>
        </div>
      </header>

      {error && <div role="alert" class="rounded-md border border-bad/30 bg-bad/5 p-3 text-sm text-bad">{error}</div>}
      {notice && <div role="status" class="rounded-md border border-ok/30 bg-ok/5 p-3 text-sm text-fg">{notice}</div>}

      <section class="rounded-lg border border-line bg-panel p-4 flex flex-col gap-3">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
          <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.service')}</span><select class={INPUT_CLASS} value={service} onChange={(e) => setService((e.target as HTMLSelectElement).value)}>{services.map((s) => <option key={s.name} value={s.name}>{s.name} · {s.driver}</option>)}</select></label>
          <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.kind')}</span><select class={INPUT_CLASS} value={kind} onChange={(e) => setKind((e.target as HTMLSelectElement).value)}><option value="">{t('knowledge.all')}</option>{knowledgeKinds.map((value) => <option key={value} value={value}>{kindName(value)}</option>)}</select></label>
          <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.reviewStatus')}</span><select class={INPUT_CLASS} value={reviewStatus} onChange={(e) => setReviewStatus((e.target as HTMLSelectElement).value)}><option value="">{t('knowledge.all')}</option><option value="needs_review">{t('knowledge.needsReview')}</option><option value="verified">{t('knowledge.verified')}</option><option value="revoked">{t('knowledge.revoked')}</option></select></label>
          <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.state')}</span><select class={INPUT_CLASS} value={state} onChange={(e) => setState((e.target as HTMLSelectElement).value)}><option value="">{t('knowledge.all')}</option><option value="current">{t('knowledge.current')}</option><option value="stale">{t('knowledge.stale')}</option><option value="retired">{t('knowledge.retired')}</option></select></label>
          <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.target')}</span><input class={INPUT_CLASS} value={target} onInput={(e) => setTarget((e.target as HTMLInputElement).value)} placeholder={t('knowledge.targetPlaceholder')} /></label>
        </div>
        <form class="flex gap-2" onSubmit={(e) => { e.preventDefault(); void load(0); }}>
          <input class={`${INPUT_CLASS} min-w-0 flex-1`} value={query} onInput={(e) => setQuery((e.target as HTMLInputElement).value)} placeholder={t('knowledge.searchPlaceholder')} />
          <button class={buttonClass('secondary')} type="submit" disabled={busy}>{t('common.search')}</button>
        </form>
        <div class="flex flex-wrap gap-2 items-center">
          <span class="text-xs text-fg-muted">{t('knowledge.selected', { count: selected.length })}</span>
          <button type="button" class={buttonClass('secondary')} disabled={busy || (!selected.length && !Object.keys(currentFilterScope).length)} onClick={() => void previewReview('approve')}>{t('knowledge.previewApprove')}</button>
          <button type="button" class={buttonClass('secondary')} disabled={busy || (!selected.length && !Object.keys(currentFilterScope).length)} onClick={() => void previewReview('revoke')}>{t('knowledge.previewRevoke')}</button>
          <span class="ml-auto text-xs text-fg-muted">{t('knowledge.total', { count: total })}</span>
        </div>
      </section>

      {reviewPreview && <section class="rounded-lg border border-warn/40 bg-warn/5 p-4 flex flex-col gap-3" aria-live="polite">
        <div><h2 class="font-semibold text-fg">{t('knowledge.reviewPreviewTitle', { action: reviewActionName(reviewPreview.action), count: reviewPreview.count })}</h2><p class="text-sm text-fg-muted">{t('knowledge.reviewPreviewHelp')}</p></div>
        <div class="max-h-56 overflow-auto text-xs">{reviewPreview.items.slice(0, 100).map((item) => <div key={item.id}>{item.id} · r{item.revision} · <span data-testid="knowledge-review-preview-kind">{kindName(item.kind)}</span> · {item.key}</div>)}{reviewPreview.items.length > 100 && <div>… {t('knowledge.previewMore', { count: reviewPreview.items.length - 100 })}</div>}</div>
        <div class="flex gap-2"><button class={buttonClass('primary')} type="button" disabled={busy} onClick={applyReview}>{t('knowledge.confirmReview')}</button><button class={buttonClass('secondary')} type="button" onClick={() => setReviewPreview(null)}>{t('common.cancel')}</button></div>
      </section>}

      <section class="rounded-lg border border-line bg-panel overflow-hidden">
        <div class="overflow-x-auto"><table class="w-full text-sm">
          <thead class="bg-panel-2 text-left text-xs text-fg-muted"><tr><th class="p-3"><input type="checkbox" aria-label={t('knowledge.selectPage')} checked={items.length > 0 && selected.length === items.length} onChange={togglePage} /></th><th class="p-3">{t('knowledge.titleColumn')}</th><th class="p-3">{t('knowledge.kind')}</th><th class="p-3">{t('knowledge.targets')}</th><th class="p-3">{t('knowledge.reviewStatus')}</th><th class="p-3">{t('knowledge.state')}</th><th class="p-3">{t('knowledge.revision')}</th><th class="p-3">{t('knowledge.actions')}</th></tr></thead>
          <tbody>{items.map((item) => <tr key={item.id} class="border-t border-line align-top">
            <td class="p-3"><input type="checkbox" checked={selected.includes(item.id)} onChange={() => toggleSelected(item.id)} aria-label={t('knowledge.selectItem', { title: item.title })} /></td>
            <td class="p-3 min-w-[220px]"><div class="font-medium text-fg">{item.title}</div><div class="mt-0.5 text-xs text-fg-muted">{item.key} · {item.locale}</div><div class="mt-1 max-w-[360px] whitespace-pre-wrap break-words text-xs text-fg-muted">{item.description}</div>{item.reviewed_at && <div class="mt-1 text-[11px] text-fg-faint">{t('knowledge.reviewedAt', { date: new Date(item.reviewed_at).toLocaleString() })}</div>}</td>
            <td class="p-3"><div>{kindName(item.kind)}</div>{item.kind === 'E' && <div class="mt-1 text-xs text-fg-muted">{artifactTypeName(item.payload?.artifact_type)}</div>}</td><td class="p-3 max-w-[220px] break-words text-xs">{item.targets?.map((target) => `${target.schema_name}.${target.object_name}${target.column_name ? `.${target.column_name}` : ''}`).join(', ') || t('knowledge.serviceScoped')}</td>
            <td class="p-3">{t(`knowledge.${item.review_status === 'needs_review' ? 'needsReview' : item.review_status}`)}</td><td class="p-3">{t(`knowledge.${item.state}`)}</td><td class="p-3 font-mono">{item.revision}</td>
            <td class="p-3 whitespace-nowrap"><button class="text-brand-fg hover:underline" type="button" onClick={() => openEdit(item)}>{t('common.edit')}</button><button class="ml-3 text-bad hover:underline" type="button" onClick={() => void deleteItem(item)}>{t('common.delete')}</button></td>
          </tr>)}</tbody>
        </table></div>
        {!items.length && <p class="p-8 text-center text-sm text-fg-muted">{busy ? t('common.loading') : t('knowledge.empty')}</p>}
        <div class="flex items-center justify-between border-t border-line p-3 text-xs text-fg-muted"><span>{t('knowledge.pageRange', { start: total ? offset + 1 : 0, end: offset + items.length, total })}</span><div class="flex gap-2"><button class={buttonClass('secondary')} type="button" disabled={busy || offset === 0} onClick={() => void load(Math.max(0, offset - 50))}>{t('knowledge.previous')}</button><button class={buttonClass('secondary')} type="button" disabled={busy || offset + items.length >= total} onClick={() => void load(offset + 50)}>{t('knowledge.next')}</button></div></div>
      </section>

      <section class="rounded-lg border border-line bg-panel p-4 flex flex-col gap-3">
        <div><h2 class="font-semibold text-fg">{t('knowledge.importTitle')}</h2><p class="mt-1 text-sm text-fg-muted">{t('knowledge.importHelp')}</p><p class="mt-1 text-xs text-fg-muted">{t('knowledge.kindCodeHelp')}</p></div>
        <div class="flex flex-wrap items-center gap-3"><input type="file" accept="application/json,.json" onChange={(e) => { const file=(e.target as HTMLInputElement).files?.[0] || null; setImportFile(file); setImportPreview(null); setImportDetail(null); setImportPreviewOffset(0); setError(''); }} /><button class={buttonClass('secondary')} type="button" disabled={busy || !importFile} onClick={previewImport}>{t('knowledge.previewImport')}</button>{importFile && <span class="text-xs text-fg-muted">{importFile.name} · {(importFile.size / 1024 / 1024).toFixed(2)} MiB</span>}</div>
        {importPreview && <div class="rounded-md border border-line bg-panel-2 p-3 flex flex-col gap-3">
          <div class="text-sm font-medium">{t('knowledge.importPreviewSummary', { create: importPreview.counts.create || 0, update: importPreview.counts.update || 0, unchanged: importPreview.counts.unchanged || 0, duplicates: importPreview.counts.duplicate_candidates || 0 })}</div>
          <p class="text-xs text-fg-muted">{t('knowledge.importReviewDetails')}</p>
          <div class="text-xs font-mono">SHA-256: {importPreview.file_sha256}</div>
          <div class="flex items-center justify-between text-xs text-fg-muted"><span>{t('knowledge.importPreviewRange', { start: importPreview.items.length ? importPreviewOffset + 1 : 0, end: Math.min(importPreviewOffset + 50, importPreview.items.length), total: importPreview.items.length })}</span><div class="flex gap-2"><button class={buttonClass('secondary', 'sm')} type="button" disabled={importDetailBusy || importPreviewOffset === 0} onClick={() => { setImportPreviewOffset(Math.max(0, importPreviewOffset - 50)); setImportDetail(null); }}>{t('knowledge.previous')}</button><button class={buttonClass('secondary', 'sm')} type="button" disabled={importDetailBusy || importPreviewOffset + 50 >= importPreview.items.length} onClick={() => { setImportPreviewOffset(importPreviewOffset + 50); setImportDetail(null); }}>{t('knowledge.next')}</button></div></div>
          <div class="max-h-[32rem] overflow-auto text-xs">{importPreview.items.slice(importPreviewOffset, importPreviewOffset + 50).map((item,index) => { const detailKey = `${item.key}\u0000${item.kind}`; const expanded = importDetail?.key === detailKey; return <div key={`${item.key}-${index}`} class="border-t border-line py-2" data-testid="knowledge-import-preview-item">
            <div class="flex flex-wrap items-center justify-between gap-2"><div class="font-medium">{importActionName(item.action)} · <span data-testid="knowledge-import-preview-kind">{kindName(item.kind)}</span> · {item.title} · {item.key}</div><button class="text-brand-fg hover:underline" type="button" disabled={importDetailBusy} onClick={() => void toggleImportDetail(item)}>{expanded ? t('knowledge.hideJson') : t('knowledge.viewJson')}</button></div>
            <div>{t('knowledge.sensitivity')}: {sensitivityName(item.sensitivity)}{item.existing_sensitivity && item.existing_sensitivity !== item.sensitivity ? ` (${t('knowledge.previousSensitivity')}: ${sensitivityName(item.existing_sensitivity)})` : ''}</div>
            {item.targets.length > 0 && <div>{t('knowledge.targets')}: {item.targets.map((target) => `${target.schema_name}.${target.object_name}${target.column_name ? `.${target.column_name}` : ''}`).join(', ')}</div>}
            {item.changed_fields?.length ? <div>{t('knowledge.changedFields')}: {item.changed_fields.join(', ')}</div> : null}
            {item.duplicate_candidates?.length ? <div class="text-warn">{t('knowledge.duplicateCandidates')}: {item.duplicate_candidates.map((candidate) => `${candidate.key}${candidate.id ? ` (#${candidate.id})` : ''}${candidate.state === 'in_import' ? ` (${t('knowledge.inCurrentImport')})` : ''}`).join(', ')}</div> : null}
            {item.expected_revision && <div>{t('knowledge.revision')}: r{item.expected_revision}</div>}
            {expanded && importDetail && <><div class="mt-2 text-xs text-fg-muted" data-testid="knowledge-import-detail-summary"><span data-testid="knowledge-import-detail-kind">{kindName(importDetail.item.kind)}</span>{importDetail.item.kind === 'E' && <> · <span>{artifactTypeName(importDetail.item.payload?.artifact_type)}</span></>}<span class="block mt-1">{t('knowledge.kindCodeHelp')}</span></div><pre class="mt-2 max-h-80 overflow-auto whitespace-pre-wrap break-words rounded bg-panel p-2 text-[11px]">{JSON.stringify(importDetail.item, null, 2)}</pre></>}
          </div>; })}</div>
          <label class="flex items-start gap-2 text-sm"><input type="checkbox" checked={approveImport} onChange={(e) => setApproveImport((e.target as HTMLInputElement).checked)} /><span>{t('knowledge.importApprove')}</span></label>
          {approveImport && <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.reviewNote')}</span><input class={INPUT_CLASS} value={reviewNote} maxLength={512} onInput={(e) => setReviewNote((e.target as HTMLInputElement).value)} /></label>}
          <div class="flex gap-2"><button class={buttonClass('primary')} type="button" disabled={busy} onClick={applyImport}>{approveImport ? t('knowledge.importAndApprove') : t('knowledge.applyImport')}</button><button class={buttonClass('secondary')} type="button" onClick={() => { setImportPreview(null); setImportDetail(null); }}>{t('common.cancel')}</button></div>
        </div>}
      </section>

      {driftItems.length > 0 && <section class="rounded-lg border border-warn/40 bg-warn/5 p-4"><h2 class="font-semibold">{t('knowledge.driftItems', { count: driftItems.length })}</h2><ul class="mt-2 list-disc pl-5 text-sm">{driftItems.slice(0,100).map((item) => <li key={item.id}>{item.key} · {item.reason}</li>)}</ul></section>}

      {editorOpen && <div class="fixed inset-0 z-50 bg-black/40 p-3 sm:p-8 overflow-auto" role="presentation" onClick={(e) => { if (e.target === e.currentTarget) closeEditor(); }}>
        <section class="mx-auto max-w-4xl rounded-lg border border-line bg-panel p-4 sm:p-6 flex flex-col gap-4" role="dialog" aria-modal="true" aria-labelledby="knowledge-editor-title">
          <header class="flex items-start justify-between gap-3"><div><h2 id="knowledge-editor-title" class="text-lg font-semibold">{editing ? t('knowledge.editTitle') : t('knowledge.addTitle')}</h2><p class="text-sm text-fg-muted">{t('knowledge.editorHelp')}</p></div><button class={buttonClass('secondary')} type="button" onClick={closeEditor}>{t('common.close')}</button></header>
          {!editing && <label class="flex max-w-xs flex-col gap-1 text-sm"><span>{t('knowledge.kind')}</span><select class={INPUT_CLASS} value={newKind} onChange={(e) => setEditorKind((e.target as HTMLSelectElement).value)}>{knowledgeKinds.map((value) => <option key={value} value={value}>{kindName(value)}</option>)}</select></label>}
          <div class="rounded-md border border-line bg-panel-2 p-3 text-sm" data-testid="knowledge-editor-kind-summary"><div class="font-medium">{kindName(editorKind)}{editorKind === 'E' ? ` · ${artifactTypeName(editorItem?.payload?.artifact_type)}` : ''}</div><p class="mt-1 text-xs text-fg-muted">{t('knowledge.kindCodeHelp')}</p></div>
          <form class="flex flex-col gap-3" onSubmit={saveItem}>
            <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.jsonItem')}</span><textarea class={`${INPUT_CLASS} min-h-[360px] font-mono text-xs leading-5`} spellcheck={false} value={editor} onInput={(e) => setEditor((e.target as HTMLTextAreaElement).value)} /></label>
            <label class="flex flex-col gap-1 text-sm"><span>{t('knowledge.reviewNote')}</span><input class={INPUT_CLASS} value={reviewNote} maxLength={512} onInput={(e) => setReviewNote((e.target as HTMLInputElement).value)} /></label>
            <label class="flex items-start gap-2 text-sm"><input type="checkbox" checked={approveOnSave} onChange={(e) => setApproveOnSave((e.target as HTMLInputElement).checked)} /><span>{t('knowledge.saveApprove')}</span></label>
            <div class="flex gap-2"><button class={buttonClass('primary')} type="submit" disabled={busy}>{busy ? t('common.loading') : approveOnSave ? t('knowledge.saveAndApprove') : t('common.save')}</button><button class={buttonClass('secondary')} type="button" onClick={closeEditor}>{t('common.cancel')}</button></div>
          </form>
        </section>
      </div>}
    </div>
  );
}
