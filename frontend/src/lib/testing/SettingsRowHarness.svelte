<script lang="ts">
  import Button from '../components/Button.svelte';
  import IntegerInput from '../components/IntegerInput.svelte';
  import RateLimitInput from '../components/RateLimitInput.svelte';
  import ScheduleEditor from '../components/ScheduleEditor.svelte';
  import Select from '../components/Select.svelte';
  import SettingsRow from '../components/SettingsRow.svelte';
  import Slider from '../components/Slider.svelte';
  import Toggle from '../components/Toggle.svelte';

  // Every base control a settings row holds, each wired through the ids the row hands it, and `many`
  // more rows to count ids over.
  let { many = 0, reason, onpress = () => {} }: { many?: number; reason?: string; onpress?: () => void } = $props();

  const OPTIONS = [
    { id: 'ru', label: 'Русский' },
    { id: 'en', label: 'English' },
  ];
</script>

<SettingsRow label="Запускать с системой" hint="Лаунчер откроется при входе">
  {#snippet children({ labelId, hintId })}
    <Toggle labelledby={labelId} describedby={hintId} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Язык" hint="Язык интерфейса">
  {#snippet children({ labelId, hintId })}
    <Select options={OPTIONS} value="ru" labelledby={labelId} describedby={hintId} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Масштаб" hint="Размер всего интерфейса" stack>
  {#snippet children({ labelId, hintId })}
    <Slider position={2} max={4} labelledby={labelId} fill valueText="100%" describedby={hintId} onchange={() => {}} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Потоки загрузки" hint="Сколько частей качать сразу" labelFor="threads">
  {#snippet children({ hintId })}
    <IntegerInput id="threads" value={4} min={1} max={16} describedby={hintId} onchange={() => {}} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Анимации" hint="Плавные переходы" note="Система просит меньше движения">
  {#snippet children({ labelId, hintId })}
    <Toggle labelledby={labelId} describedby={hintId} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Оверлей" hint="Панель поверх игры" disabledReason={reason}>
  {#snippet children({ labelId, hintId, disabled })}
    <Toggle labelledby={labelId} describedby={hintId} {disabled} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Без подсказки">
  {#snippet children({ labelId, hintId })}
    <Toggle labelledby={labelId} describedby={hintId} />
  {/snippet}
</SettingsRow>

<!-- A disabled row whose switch is on, and a part below with a link that says why. -->
<SettingsRow label="Запись" hint="Пишет видео игры" disabledReason={reason}>
  {#snippet children({ labelId, hintId, disabled })}
    <Toggle checked labelledby={labelId} describedby={hintId} {disabled} />
  {/snippet}
  {#snippet below({ labelId })}
    <button type="button" aria-labelledby={labelId}>Папка записей</button>
    <a href="#why">Почему недоступно</a>
  {/snippet}
</SettingsRow>

<!-- A held row whose controls say the reason themselves: described by the hint and the note, the reason
     their own. -->
<SettingsRow label="Синхронизация" hint="Прогресс в облаке" note="Последняя попытка не удалась" disabledReason={reason}>
  {#snippet children({ labelId, detailIds, disabled, reason: why })}
    <Toggle labelledby={labelId} describedby={detailIds} {disabled} reason={why} onchange={onpress} />
    <Button size="sm" aria-describedby={detailIds} {disabled} reason={why} onclick={onpress}>Синхронизировать</Button>
  {/snippet}
</SettingsRow>

<!-- Held rows of the controls that hold a value: each says the row's reason itself and is described by
     the hint the row hands it without the reason. -->
<SettingsRow label="Предел скорости" hint="Входящий трафик" disabledReason={reason} stack>
  {#snippet children({ labelId, detailIds, disabled, reason: why })}
    <Slider position={2} max={4} labelledby={labelId} fill valueText="20 МБ/с" describedby={detailIds} {disabled} reason={why} onchange={onpress} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Кадров в секунду" hint="Предел частоты кадров" labelFor="fps" disabledReason={reason}>
  {#snippet children({ detailIds, disabled, reason: why })}
    <IntegerInput id="fps" value={60} min={10} max={240} describedby={detailIds} {disabled} reason={why} onchange={onpress} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Отдача" hint="Исходящий трафик" disabledReason={reason}>
  {#snippet children({ labelId, detailIds, disabled, reason: why })}
    <RateLimitInput value={3 * 1024 * 1024} presets={[1, 5, 10]} labelledby={labelId} describedby={detailIds} {disabled} reason={why} onchange={onpress} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Расписание" hint="Вне окон загрузки стоят" disabledReason={reason}>
  {#snippet below({ labelId, detailIds, disabled, reason: why })}
    <ScheduleEditor windows={[{ days: [1, 2], from: '01:00', to: '07:00' }]} labelledby={labelId} describedby={detailIds} {disabled} reason={why} onchange={onpress} />
  {/snippet}
</SettingsRow>

<SettingsRow label="Папки библиотеки">
  {#snippet below({ labelId })}
    <ul aria-labelledby={labelId}>
      <li>D:\Games</li>
    </ul>
  {/snippet}
</SettingsRow>

{#each { length: many } as _, index (index)}
  <SettingsRow label={`Строка ${index}`} hint="Подсказка">
    {#snippet children({ labelId, hintId })}
      <Toggle labelledby={labelId} describedby={hintId} />
    {/snippet}
  </SettingsRow>
{/each}
