import type { MessageKey } from '../../../../web/ui-kit';

/** A tool that people come from, and how to export from it. The steps are one text, one per line. */
export interface Tool {
  name?: string;
  called?: MessageKey;
  formats: string;
  steps: MessageKey;
  lost: MessageKey;
  note?: MessageKey;
}

export const TOOLS: Tool[] = [
  {
    name: 'Trello',
    formats: 'JSON',
    steps: 'core.import.trello_steps',
    lost: 'core.import.trello_lost',
    note: 'core.import.trello_note',
  },
  { name: 'Asana', formats: 'CSV', steps: 'core.import.asana_steps', lost: 'core.import.asana_lost' },
  {
    name: 'ClickUp',
    formats: 'CSV, Excel',
    steps: 'core.import.clickup_steps',
    lost: 'core.import.clickup_lost',
    note: 'core.import.clickup_note',
  },
  { name: 'monday.com', formats: 'Excel', steps: 'core.import.monday_steps', lost: 'core.import.monday_lost' },
  { name: 'Microsoft Planner', formats: 'Excel', steps: 'core.import.planner_steps', lost: 'core.import.planner_lost' },
  { name: 'Notion', formats: 'ZIP, CSV', steps: 'core.import.notion_steps', lost: 'core.import.notion_lost' },
  { name: 'Jira', formats: 'CSV', steps: 'core.import.jira_steps', lost: 'core.import.jira_lost' },
  { name: 'Perfex CRM', formats: 'CSV, Excel', steps: 'core.import.perfex_steps', lost: 'core.import.perfex_lost' },
  {
    called: 'core.import.other_tool',
    formats: 'CSV, Excel, JSON',
    steps: 'core.import.other_steps',
    lost: 'core.import.other_lost',
  },
];
