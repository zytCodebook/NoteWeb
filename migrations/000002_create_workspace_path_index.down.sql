DELETE FROM app_meta WHERE
    LEFT(`key`, 17) = 'path_key_profile:' OR
    LEFT(`key`, 22) = 'path_key_fold_version:' OR
    LEFT(`key`, 17) = 'index_generation:';
DROP TABLE workspace_path_index;
