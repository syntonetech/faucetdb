import { useState } from 'preact/hooks';
import { ServiceRecord } from '../components/ConnectionForm';
import { DatabaseEditorActions, DatabaseEditorBody, useDatabaseEditor } from '../components/DatabaseDrawer';
import { Icon } from '../components/Icon';
import { Button, Field, Input, Notice, PasswordInput, useId } from '../components/ui';
import { ApiError, errorMessage } from '../hooks/useApi';
import { useI18n } from '../i18n/provider';
import { LanguageSwitcher } from '../components/LanguageSwitcher';

type Step = 'admin' | 'database' | 'done';

const STEPS: { key: Step; labelKey: string }[] = [
  { key: 'admin', labelKey: 'setup.steps.admin' },
  { key: 'database', labelKey: 'setup.steps.database' },
  { key: 'done', labelKey: 'setup.steps.done' },
];

/**
 * First-run setup. Shown when the server has no admin account yet.
 * `onComplete` receives the page to open next.
 */
export function Setup({ onComplete }: { onComplete: (next?: string) => void }) {
  const { t } = useI18n();
  const [step, setStep] = useState<Step>('admin');
  const [saved, setSaved] = useState<ServiceRecord | null>(null);
  const currentIdx = STEPS.findIndex((s) => s.key === step);

  return (
    <div class="min-h-screen px-4 py-10 sm:py-14">
      <div class="fixed right-4 top-4"><LanguageSwitcher /></div>
      <div class="max-w-[640px] mx-auto">
        <div class="flex items-center gap-2.5 mb-8">
          <img src="/faucet-icon.svg" alt="" width="28" height="28" />
          <span class="text-lg font-semibold tracking-[-0.01em] text-fg">Faucet</span>
        </div>

        <ol class="flex flex-col sm:flex-row gap-2 sm:gap-6 mb-8" aria-label={t('setup.progress')}>
          {STEPS.map((s, i) => {
            const done = i < currentIdx;
            const current = i === currentIdx;
            return (
              <li key={s.key} class="flex items-center gap-2" aria-current={current ? 'step' : undefined}>
                <span
                  class={`inline-flex items-center justify-center w-6 h-6 rounded-full text-xs font-semibold ${
                    done ? 'bg-brand text-white' : current ? 'border-2 border-brand text-brand-fg' : 'border border-line-strong text-fg-faint'
                  }`}
                >
                  {done ? <Icon name="check" size={13} /> : i + 1}
                </span>
                <span class={`text-sm ${current ? 'text-fg font-medium' : 'text-fg-muted'}`}>{t(s.labelKey)}</span>
              </li>
            );
          })}
        </ol>

        {step === 'admin' && <AdminStep onDone={() => setStep('database')} />}
        {step === 'database' && (
          <DatabaseStep
            onSaved={(svc) => {
              setSaved(svc);
              setStep('done');
            }}
            onSkip={() => setStep('done')}
          />
        )}
        {step === 'done' && <DoneStep service={saved} onComplete={onComplete} />}
      </div>
    </div>
  );
}

function AdminStep({ onDone }: { onDone: () => void }) {
  const { t } = useI18n();
  const [form, setForm] = useState({ email: '', password: '', confirm: '' });
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const ids = { email: useId('email'), pass: useId('pass'), confirm: useId('confirm') };
  const mismatch = form.confirm.length > 0 && form.confirm !== form.password;
  const short = form.password.length > 0 && form.password.length < 8;

  async function submit(e: Event) {
    e.preventDefault();
    if (form.password !== form.confirm) return setError(t('setup.passwordMismatch'));
    if (form.password.length < 8) return setError(t('setup.passwordMinLength'));
    setSaving(true);
    setError(null);
    try {
      let res: Response;
      try {
        res = await fetch('/api/v1/setup', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ email: form.email, password: form.password }),
        });
      } catch (err) {
        if ((err as Error)?.name === 'AbortError') throw err;
        throw new ApiError('Faucet is not reachable. Check that the server is running.', 0);
      }
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new ApiError(data.error?.message || t('setup.createFailed', { status: res.status }), res.status);
      if (data.session_token) localStorage.setItem('faucet_session', data.session_token);
      localStorage.setItem('faucet_admin_email', form.email);
      onDone();
    } catch (err) {
      setError(errorMessage(err, t('setup.createFailedGeneric')));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <h1 class="text-2xl font-semibold tracking-[-0.015em] text-fg">{t('setup.welcomeTitle')}</h1>
      <p class="text-base text-fg-muted mt-2 mb-7 max-w-[56ch]">
        {t('setup.welcomeDescription')}
      </p>
      <div class="flex flex-col gap-4 max-w-[400px]">
        {error && <Notice tone="bad" title={error} />}
        <Field label={t('auth.email')} htmlFor={ids.email}>
          <Input id={ids.email} type="email" value={form.email} onValue={(email) => setForm({ ...form, email })} autocomplete="username" autoFocus placeholder="you@example.com" />
        </Field>
        <Field label={t('auth.password')} htmlFor={ids.pass} hint={t('setup.passwordMinLength')} error={short ? t('setup.passwordMinLength') : null}>
          <PasswordInput id={ids.pass} value={form.password} onValue={(password) => setForm({ ...form, password })} autocomplete="new-password" invalid={short} />
        </Field>
        <Field label={t('setup.confirmPassword')} htmlFor={ids.confirm} error={mismatch ? t('setup.passwordMismatch') : null}>
          <PasswordInput id={ids.confirm} value={form.confirm} onValue={(confirm) => setForm({ ...form, confirm })} autocomplete="new-password" invalid={mismatch} />
        </Field>
        <Button type="submit" variant="primary" loading={saving} disabled={!form.email || !form.password || !form.confirm} class="mt-2 self-start">
          {t('setup.createAccount')}
        </Button>
      </div>
    </form>
  );
}

function DatabaseStep({ onSaved, onSkip }: { onSaved: (svc: ServiceRecord) => void; onSkip: () => void }) {
  const { t } = useI18n();
  const editor = useDatabaseEditor({ open: true, onSaved: (svc) => onSaved(svc) });
  return (
    <div>
      <h1 class="text-2xl font-semibold tracking-[-0.015em] text-fg">{t('setup.connectDatabaseTitle')}</h1>
      <p class="text-base text-fg-muted mt-2 mb-7 max-w-[56ch]">
        {t('setup.connectDatabaseDescription')}
      </p>
      <DatabaseEditorBody editor={editor} />
      <div class="flex flex-wrap items-center gap-2 mt-8 pt-5 border-t border-line">
        <Button variant="ghost" onClick={onSkip}>{t('common.skipForNow')}</Button>
        <span class="flex-1" />
        <DatabaseEditorActions editor={editor} saveLabel={t('database.addDatabase')} />
      </div>
    </div>
  );
}

function DoneStep({ service, onComplete }: { service: ServiceRecord | null; onComplete: (next?: string) => void }) {
  const { t } = useI18n();
  if (!service) {
    return (
      <div>
        <h1 class="text-2xl font-semibold tracking-[-0.015em] text-fg">{t('setup.accountReady')}</h1>
        <p class="text-base text-fg-muted mt-2 mb-7 max-w-[56ch]">
          {t('setup.connectLaterDescription')}
        </p>
        <div class="flex flex-wrap gap-2">
          <Button variant="primary" icon="plus" onClick={() => onComplete('/services?add=1')}>{t('services.addDatabase')}</Button>
          <Button variant="ghost" onClick={() => onComplete('/')}>{t('setup.goToOverview')}</Button>
        </div>
      </div>
    );
  }
  return (
    <div>
      <h1 class="text-2xl font-semibold tracking-[-0.015em] text-fg">
        {t('setup.serviceIsLive', { name: service.name })}
      </h1>
      <p class="text-base text-fg-muted mt-2 mb-7 max-w-[56ch]">
        {t('setup.serviceLiveDescription', { name: service.name })}
      </p>
      <div class="grid sm:grid-cols-3 gap-3">
        <NextCard icon="table" titleKey="setup.next.browseTitle" bodyKey="setup.next.browseBody" onClick={() => onComplete(`/schema?service=${encodeURIComponent(service.name)}`)} />
        <NextCard icon="key" titleKey="setup.next.apiKeyTitle" bodyKey="setup.next.apiKeyBody" onClick={() => onComplete('/api-keys')} />
        <NextCard icon="sparkle" titleKey="setup.next.mcpTitle" bodyKey="setup.next.mcpBody" onClick={() => onComplete('/mcp-config')} />
      </div>
      <Button variant="ghost" class="mt-6 -ml-3" onClick={() => onComplete('/')}>{t('setup.goToOverview')}</Button>
    </div>
  );
}

function NextCard({ icon, titleKey, bodyKey, onClick }: { icon: 'table' | 'key' | 'sparkle'; titleKey: string; bodyKey: string; onClick: () => void }) {
  const { t } = useI18n();
  return (
    <button type="button" onClick={onClick} class="text-left p-4 rounded-[10px] border border-line bg-panel hover:border-line-strong hover:bg-panel-2 transition-colors">
      <Icon name={icon} size={18} class="text-brand-fg" />
      <p class="text-base font-medium text-fg mt-3">{t(titleKey)}</p>
      <p class="text-sm text-fg-muted mt-0.5">{t(bodyKey)}</p>
    </button>
  );
}
