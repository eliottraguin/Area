# Écrans, suivi des workflows et navigation React Native

## Construire les parcours d’AREA

- Utiliser le routeur et le point d’entrée existants. Garder l’adresse du serveur, la connexion, la liste et les détails dans les écrans prévus. Après connexion ou changement de compte, vérifier la navigation Retour et l’accès direct aux écrans protégés.
- Afficher la liste et le dernier statut des workflows à partir des réponses serveur. Distinguer la configuration activée ou désactivée de l’état d’une exécution. Présenter l’historique, les étapes et les erreurs effectivement prévues par le contrat et le jalon. Employer des libellés utiles même lorsque le serveur renvoie un état encore inconnu du client.
- Lorsqu’une mutation d’activation ou de désactivation est au périmètre, envoyer l’action correspondant à l’intention. Indiquer l’envoi, rendre le contrôle indisponible pendant l’opération si nécessaire et mettre à jour l’écran avec la réponse confirmée. Pour une stratégie optimiste déjà adoptée, revenir à l’état cohérent si l’appel échoue.
- Pour une exécution acceptée en asynchrone, représenter l’acceptation et la progression selon les états publiés par l’API. Ne présenter la réussite qu’à partir d’un état serveur correspondant. Laisser la création et la modification des étapes au builder web.

## Gérer l’état et l’ergonomie native

- Réutiliser le système de cache et les composants du dépôt. Garder les données serveur dans leur source commune et les valeurs de formulaire dans l’écran concerné. Annuler les requêtes ou ignorer les résultats obsolètes quand l’écran, le compte ou le serveur change.
- Prévoir un rafraîchissement explicite et, si nécessaire, au retour au premier plan. Si un polling est requis, éviter les requêtes simultanées et l’arrêter quand l’écran perd le focus ou que l’état suivi est terminal, selon les conventions.
- Vérifier le bouton Retour, le clavier logiciel, les zones sûres et le rendu sur un écran étroit. Utiliser des clés stables. Pour un historique long, utiliser une liste virtualisée si le projet en a besoin et respecter la pagination de l’API.
- Donner aux erreurs récupérables un libellé et une action compréhensibles. Préserver une adresse ou une saisie utile si la connexion échoue, sans conserver de secret inutile.
