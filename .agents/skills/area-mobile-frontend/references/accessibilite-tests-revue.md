# Accessibilité, traductions, tests et revue Android

## Vérifier l’expérience réelle

- Suivre la cible WCAG AA d’AREA. Donner aux contrôles des noms, rôles, états et valeurs accessibles. Accompagner la couleur des statuts d’un libellé, rendre les erreurs compréhensibles et annoncer les transitions importantes sans répéter chaque rafraîchissement.
- Vérifier TalkBack : ordre de lecture, des intitulés explicites, navigation entre écrans, sélecteurs, états activés ou désactivés et retour du focus après un dialogue. Vérifier aussi les cibles tactiles, les contrastes, la police agrandie et l’affichage sur un écran étroit.
- Utiliser les catalogues partagés pour les libellés, erreurs et annonces accessibles. Respecter les pluriels et formats de date. Vérifier FR/EN sur le parcours modifié et afficher les identifiants techniques avec des libellés adaptés quand ils sont visibles par l’utilisateur.
- Pour l’audit d’accessibilité, consigner le périmètre, le dispositif de test, les constats et corrections. Indiquer les parcours restant à tester.

## Choisir les vérifications utiles

| Changement | Preuve attendue |
|---|---|
| Écran ou navigation | Test ciblé sur les interactions réelles, état vide, erreur ou accès depuis le bouton Retour selon le diff. |
| Adresse API ou session | Deux serveurs simulés ou contrôlés, changement d’adresse, session précédente écartée, et réponse tardive ignorée. |
| Suivi ou mutation | Statut serveur, comportement pendant l’envoi, réponse de refus et état après une nouvelle lecture. |
| Configuration native | Compilation, installation et exécution sur Android. Vérifier la redirection, la permission ou la dépendance modifiée. |
| Accessibilité | Contrôles utiles accessibles avec TalkBack, ordre de lecture et rendu avec une taille de police agrandie. |

- Lancer lint, contrôle TypeScript et tests via les scripts du workspace. Utiliser les outils déjà adoptés, par exemple React Native Testing Library pour les interactions et un dispositif natif pour les parcours complets. Ajouter un test quand il apporte une preuve absente de la suite existante.
- En revue, présenter les régressions par impact. Relier chaque constat à un fichier et une ligne, une condition et un résultat observable. Exemple : après changement d’adresse, une réponse de l’ancien serveur met à jour la liste. Ignorer ces résultats et tester un changement pendant un chargement.
- Donner le verdict, les commandes réellement exécutées et les écarts entre tests sur simulateur, appareil, API simulée et API réelle.

- [React Native · Accessibilité](https://reactnative.dev/docs/accessibility)
