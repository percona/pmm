import { useCallback } from 'react';
import { useAssistant } from '../assistantContext';
import { alertsPrompt, type AlertSubject } from './alerts.utils';

// Asks about one or several alerts in a new chat, which remembers their rules.
export const useInvestigateAlerts = () => {
  const { askInNewChat } = useAssistant();
  return useCallback(
    (alerts: AlertSubject[]) =>
      askInNewChat(alertsPrompt(alerts), {
        alertRuleUids: [
          ...new Set(alerts.flatMap(({ ruleUid }) => ruleUid ?? [])),
        ],
      }),
    [askInNewChat]
  );
};
