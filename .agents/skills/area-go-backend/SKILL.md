---
name: area-go-backend
description: "Développer, dépanner et relire le backend complet du projet Epitech AREA. Utiliser pour Go et Chi v5 avec net/http, OpenAPI, PostgreSQL et pgx, les requêtes SQL et migrations, le worker Go et River, les workflows, hooks, connecteurs, comptes et sessions, administration, confidentialité des données, tests, Docker Compose et livraison du backend."
---

# Backend Go d’AREA

## Partir du produit et de ses décisions

1. Lire les consignes, le go.mod applicable, les points d’entrée, la spec OpenAPI, les migrations et la CI concernés. Distinguer les benchmarks et les prototypes du code livré. Vérifier les versions épinglées et le périmètre du jalon avant d’adopter un nouvel outil.
2. Appliquer le choix d’équipe : router avec Chi v5 et utiliser les handlers et middlewares standard net/http. Décoder, valider et encoder les entrées et réponses au niveau HTTP. Si aucune source OpenAPI n’est établie, proposer un fichier openapi.yaml versionné comme référence. Adopter une génération de code uniquement si le dépôt ou l’équipe l’a retenue.
3. Suivre le monolithe modulaire décrit par le dépôt : une image serveur, un binaire Go exécuté dans les rôles api et worker, et une migration préalable. Les rôles partagent PostgreSQL, et River y stocke les jobs. Respecter les interfaces entre modules et la responsabilité de chacun sur ses tables. Identifier les noms et chemins effectivement utilisés avant de créer ou déplacer des fichiers.
4. Si les documents historiques divergent, retenir la dernière décision explicite et signaler l’écart quand il affecte la livraison. Consulter le [choix d’architecture](https://github.com/eliottraguin/Area/blob/main/docs/technical_choices/architecture-choice.md) et les ADR sur [Go](https://github.com/eliottraguin/Area/blob/main/docs/adr/0001-backend-language.md) et [PostgreSQL](https://github.com/eliottraguin/Area/blob/main/docs/adr/0002-persistence-engine.md).

## Choisir le mode de travail

- **Développer ou corriger.** Suivre le parcours utilisateur jusqu’au serveur, au service métier, à la base ou au worker. Implémenter la plus petite modification complète, en traitant les données déjà présentes, les erreurs, les annulations et les tentatives concurrentes. Vérifier le point d’entrée réellement exécuté.
- **Relire.** Examiner le diff et ses appelants. Présenter les constats par gravité avec fichier et ligne, conditions, impact et correction ciblée. Distinguer défaut confirmé, risque à vérifier et préférence de style. Modifier le code quand la demande couvre aussi la correction.
- **Diagnostiquer ou arbitrer.** Suivre la requête, la transaction, la mise en file et le job selon le symptôme. Corréler les identifiants utiles et étayer le choix par une trace, un état observable ou un test. Expliquer le compromis et les conditions qui justifieraient de le revoir.

## Garanties à préserver

- Garder le contrat et les erreurs cohérents pour les deux clients. Appliquer les permissions côté serveur. Exclure les secrets des réponses, traces et arguments de jobs.
- Quand un événement, un run et un job forment un seul résultat, les écrire dans la même transaction PostgreSQL avec River InsertTx et confirmer l’acceptation après le commit. Distinguer le doublon d’événement, la nouvelle tentative d’un job et le doublon d’un effet externe.
- Réutiliser les modules et les primitives existantes. Utiliser le contexte de la requête ou du job pour les appels bloquants. Borner les délais et préserver la compatibilité des données, des jobs déjà en file et du déploiement précédent si nécessaire.

## Charger les références utiles

- [Serveur Chi et OpenAPI](references/chi-openapi.md) pour les routes, les middlewares, le contrat et les réponses HTTP.
- [PostgreSQL et migrations](references/postgresql.md) pour pgx, les requêtes, les contraintes, les transactions et les déploiements de schéma.
- [Worker River](references/worker-river.md) pour la mise en file, les checkpoints, la reprise et les retries.
- [Métier, hooks et connecteurs](references/workflows-hooks-connecteurs.md) pour le modèle de workflows, le catalogue, les événements et les intégrations.
- [Identité et données utilisateur](references/identite-et-donnees.md) pour les comptes, OAuth2 et OIDC, les sessions, l’administration et la confidentialité.
- [Revue, tests et livraison](references/revue-et-verification.md) pour les vérifications, la CI, Docker Compose et l’exploitation.

## Terminer avec des preuves

Exécuter les vérifications pertinentes dans le module concerné. Vérifier les succès et les erreurs susceptibles de changer, à travers le routeur, une base de test ou le worker réel selon le cas. Donner les choix qui affectent l’équipe, les commandes, les résultats et les vérifications encore bloquées.
