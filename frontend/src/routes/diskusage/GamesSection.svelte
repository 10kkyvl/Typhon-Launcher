<script lang="ts">
  import { createRecycledList, type RowSlot } from '../../lib/utils/recycledList.svelte';
  import { ChevronDown } from '@lucide/svelte';
  import Button from '../../lib/components/Button.svelte';
  import Chip from '../../lib/components/Chip.svelte';
  import DropdownMenu from '../../lib/components/DropdownMenu.svelte';
  import StatusBadge from '../../lib/components/StatusBadge.svelte';
  import { ageOf, ageText, gameGates, isStale, type GameSort } from '../../lib/diskusage/usage';
  import { openMoveGame } from '../../lib/game/actions/move';
  import { msg } from '../../lib/i18n';
  import { isEmulated } from '../../lib/library/emulation';
  import type { GameUsage } from '../../lib/services/diskusage';
  import { libraryGamesById } from '../../lib/stores/library';
  import { activeMoves, holdingMove } from '../../lib/stores/relocate';
  import { usageSectionIds } from './sections';
  import UsageRow from './UsageRow.svelte';
  import UsageSection from './UsageSection.svelte';
  import { size, total } from './usageSizes';

  // The installed games: their marks, when each was last played, the sort menu, Move and Remove with
  // their gates (the scan's flags, a move under way, Go's refusal to move an emulated game).
  let {
    games,
    totalBytes,
    now,
    sort,
    sortLabels,
    onsort,
    onremove,
  }: {
    /** Already sorted by `sort`. */
    games: GameUsage[];
    totalBytes: number;
    now: number;
    sort: GameSort;
    sortLabels: Record<GameSort, string>;
    onsort: (sort: GameSort) => void;
    onremove: (game: GameUsage) => void;
  } = $props();

  const rows = createRecycledList({
    count: () => games.length,
    keyOf: (index) => games[index]?.id,
    indexOf: (id) => games.findIndex((game) => game.id === id),
    estimate: 78,
    columns: 1,
    memory: 'disk-games',
  });
  const windowed = $derived(games.length > 64);
  // The removal dialog finds the next control in document order.
  const ordered = $derived(rows.rows.toSorted((a, b) => a.row - b.row));
</script>

<UsageSection
  view={windowed ? rows : undefined}
  id={usageSectionIds.games}
  title={msg('diskusage.gamesTitle')}
  count={games.length}
  hint={msg('diskusage.gamesHint')}
  total={total(totalBytes, games.some((g) => g.sizeUnknown))}
>
  {#snippet tools()}
    <DropdownMenu
      items={(['size', 'played'] as const).map((id) => ({ id, label: sortLabels[id], checked: sort === id }))}
      onselect={(id) => onsort(id as GameSort)}
    >
      {#snippet trigger({ props })}
        <Chip {...props}>
          {msg('diskusage.sortLabel', { sort: sortLabels[sort] })}
          <ChevronDown size="1.4rem" strokeWidth={1.8} />
        </Chip>
      {/snippet}
    </DropdownMenu>
  {/snippet}
  {#snippet item(game: GameUsage, slot?: RowSlot)}
    {@const hold = holdingMove($activeMoves, game.id)}
    {@const gates = gameGates(game, {
      moving: hold ? hold.scope : null,
      emulated: isEmulated($libraryGamesById.get(game.id)),
    })}
    <UsageRow
      key="games:{game.id}"
      position={slot}
      count={games.length}
      title={game.title}
      gameId={$libraryGamesById.has(game.id) ? game.id : null}
      path={game.installDir}
      played={ageText(ageOf(game.lastPlayed, now))}
      size={size(game)}
    >
      {#snippet badges()}
        {#if game.external}
          <StatusBadge kind="neutral" label={msg('diskusage.external')} plain />
        {/if}
        {#if game.linked}
          <StatusBadge kind="neutral" label={msg('diskusage.linked')} hint={msg('diskusage.linkedHint')} plain />
        {/if}
        {#if game.missing}
          <StatusBadge kind="warning" label={msg('diskusage.missing')} plain />
        {/if}
        {#if game.running}
          <StatusBadge kind="accent" label={msg('diskusage.running')} plain />
        {/if}
        {#if isStale(game.lastPlayed, now)}
          <StatusBadge kind="warning" label={msg('diskusage.stale')} plain />
        {/if}
      {/snippet}
      {#snippet actions()}
        {#if !game.external}
          <Button size="sm" data-row-control="move" disabled={gates.move !== null} reason={gates.move ? msg(gates.move) : ''} onclick={() => openMoveGame(game.id)}>
            {msg('diskusage.move')}
          </Button>
          <Button size="sm" variant="danger" data-row-control="remove" disabled={gates.remove !== null} reason={gates.remove ? msg(gates.remove) : ''} onclick={() => onremove(game)}>
            {msg('diskusage.remove')}
          </Button>
        {/if}
      {/snippet}
    </UsageRow>
  {/snippet}
  {#if windowed}
    {#each ordered as slot (slot.slot)}
      {@render item(games[slot.row], slot)}
    {/each}
  {:else}
    {#each games as game (game.id)}
      {@render item(game)}
    {/each}
  {/if}
</UsageSection>
