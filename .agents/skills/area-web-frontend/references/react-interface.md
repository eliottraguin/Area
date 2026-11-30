# React, interface et builder AREA

## Composants et état

- Séparer la présentation des détails du transport HTTP en réutilisant le client et les hooks du projet. Dériver les affichages calculables au rendu. Réserver les effets aux synchronisations avec une ressource externe et nettoyer les abonnements, délais ou requêtes concernés au changement de vue.
- Initialiser les formulaires d’édition à partir du modèle reçu et conserver les champs qui doivent survivre à la sauvegarde. Identifier les éléments de liste avec un identifiant stable, y compris à la création ou lors d’un réordonnancement.
- Conserver les filtres et paramètres dans l’URL quand le routeur et le parcours exigent une navigation partageable. Vérifier l’historique, les liens directs et la restauration au rechargement pour les écrans concernés.

## Builder de workflows

- Suivre la forme retenue dans l’architecture d’AREA. Présenter un déclencheur, une liste ordonnée d’étapes et, si elle existe, une condition avec deux branches sans imbrication ni fusion. Vérifier les limites exactes dans le contrat ou les critères du ticket avant de construire la représentation.
- Charger les services, Actions et REActions depuis le catalogue exposé selon le contrat. Conserver leurs identifiants stables et distinguer leurs libellés des valeurs envoyées. En édition, signaler une option ou une connexion devenue indisponible et préserver les autres données du brouillon.
- Permettre l’ajout, la suppression et le réordonnancement au clavier lorsque le parcours le demande. Après une action, placer le focus sur un élément pertinent et annoncer le résultat si le changement est invisible à un lecteur d’écran.
- Vérifier le cycle complet d’une automatisation représentative. Choisir le déclencheur et les actions, ajouter une condition si la tâche la couvre, afficher les erreurs, enregistrer puis rouvrir l’automatisation et retrouver la même configuration. Pour un parcours d’édition, vérifier aussi les automatisations existantes.

## Accessibilité et traductions

- Respecter la cible WCAG AA décrite par le projet. Employer des contrôles natifs quand ils conviennent, des noms accessibles pour les icônes interactives, des titres structurés et des descriptions d’erreur liées aux champs. Utiliser un indicateur visible en plus de la couleur pour les statuts.
- Vérifier l’ordre de tabulation, le focus dans les dialogues et son retour à la fermeture. Tester le reflow à 320 px lorsque le builder ou la mise en page change. Pour un contrôle déplacé ou modifié, vérifier le parcours au clavier même si un audit automatique passe.
- Suivre la convention du catalogue i18n pour les chaînes visibles et les noms accessibles. Passer par les mécanismes existants de pluriel et de formatage localisé. Vérifier les langues affectées, notamment les libellés longs, les validations et le changement de langue.

[Documentation React sur les effets](https://react.dev/learn/you-might-not-need-an-effect)
