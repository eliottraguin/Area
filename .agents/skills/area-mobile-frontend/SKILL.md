---
name: area-mobile-frontend
description: "Développer, corriger, diagnostiquer et relire uniquement le client Android d’AREA en React Native, TypeScript et Expo. Utiliser pour les écrans et la navigation native, le suivi des workflows, les statuts et exécutions, l’activation ou désactivation, l’adresse configurable du serveur, OpenAPI, les sessions mobiles, les tests, l’accessibilité TalkBack, les traductions FR/EN et la construction ou l’installation d’un APK avec Expo et Gradle."
---

# Frontend mobile d’AREA

## Partir du client réellement livré

1. Lire les consignes du dépôt et le périmètre du jalon. Consulter le [choix d’architecture](https://github.com/eliottraguin/Area/blob/main/docs/technical_choices/architecture-choice.md), les ADR pertinents et le contrat OpenAPI de l’API Go + Chi. Les décisions d’équipe les plus récentes gouvernent le périmètre et les outils.
2. Repérer le paquet Android, le manifeste, le lockfile, la configuration Expo, la navigation, le client HTTP, les traductions, les tests et la CI. Le monorepo prévoit mobile/, un client API et des traductions partagés. Vérifier leurs chemins réels et les versions avant d’ajouter une dépendance.
3. Intervenir sur le frontend Android. Consulter l’API et les paquets partagés pour intégrer les écrans. Appliquer le périmètre retenu : le web construit les workflows, Android les consulte et les pilote. Pour le MVP convenu, raccorder Android après validation du parcours web et backend, avec adresse configurable, connexion locale, liste et dernier statut. L’historique détaillé, l’activation, la désactivation et OIDC rejoignent les jalons prévus par l’équipe.

## Développer, diagnostiquer ou relire

- **Développer ou corriger.** Partir d’un parcours et d’une réponse API réelle ou simulée selon la tâche. Réutiliser les composants, styles, mécanismes de navigation et conventions TypeScript. Traiter chargement, état vide, erreur, accès refusé, succès et réessai. Vérifier le point d’entrée réellement utilisé et les états de l’application au retour d’arrière-plan.
- **Diagnostiquer.** Suivre le trajet action → état React → requête → réponse → cache → rendu. Pour un problème Android, distinguer la navigation, l’URL effective, la configuration native, la connectivité et le build installé. Confirmer l’hypothèse par une observation ou un test.
- **Relire.** Donner d’abord les constats étayés par gravité, avec fichier et ligne, prérequis, impact utilisateur et correction ciblée. Distinguer défaut confirmé, risque conditionnel et préférence de style. Examiner les parcours et l’APK touchés. Modifier le code si la demande porte aussi sur la correction.

## Garanties à préserver

- Distinguer l’état de l’écran de l’état confirmé par le serveur. Empêcher la soumission multiple, traiter les réponses tardives et garder les données utiles après un échec.
- Associer la session, les requêtes et le cache au serveur et au compte actifs. Garder les jetons hors du bundle, des URL, des journaux et des messages affichés.
- Vérifier les interactions natives et les libellés accessibles, ainsi que les chaînes FR/EN du parcours. Tester sur Android et consigner exactement le type de build, l’appareil et le serveur utilisés.

## Références à charger selon la tâche

- [Écrans et navigation React Native](references/ecrans-react-native.md) pour les parcours, la consultation, le pilotage et les états d’interface.
- [OpenAPI, réseau et sessions Android](references/api-reseau-session.md) pour l’adresse du serveur, le client typé, l’authentification et la cohérence du cache.
- [Expo, Gradle et APK](references/expo-gradle-apk.md) pour la configuration native, le débogage et la livraison installable.
- [Accessibilité, traductions et revue](references/accessibilite-tests-revue.md) pour TalkBack, FR/EN, le choix des tests et l’avis technique.

## Terminer avec des preuves

Exécuter les scripts pertinents du paquet mobile et les tests du parcours modifié. Si la tâche affecte le réseau, la navigation, la configuration native ou le build, privilégier une vérification sur un APK installé. Résumer le résultat, les commandes exécutées, l’environnement et toute preuve encore manquante.
